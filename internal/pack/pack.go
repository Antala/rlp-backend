// Package pack checks a language pack in format 1 against the rules rlp-app's parser applies when it installs one.
package pack

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// ManifestLimit is the most pack.json may hold.
	ManifestLimit = 2 << 20
	// FilesLimit is the most a pack's listed files may hold together.
	FilesLimit = 64 << 20

	ManifestName = "pack.json"
	newestFormat = 1
	// The server and the dataset builder refuse a longer consent version, counting code points.
	versionLimit = 64
)

// Pack is what the dashboard and the command line say about a pack. ID and Version are empty unless valid.
type Pack struct {
	Format         int
	ID             string
	Version        string
	Name           string
	ConsentVersion string
	Files          []File
}

// File is a file the pack lists, with the size and checksum it must match.
type File struct {
	Path   string
	Bytes  int64
	SHA256 string
}

// Problem is one fault in a pack. Where names a field, a prompt or a listed file, never an unlisted file.
type Problem struct {
	Where   string
	Message string
}

func (problem Problem) String() string {
	return problem.Where + ": " + problem.Message
}

var (
	idPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	pathPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	regionPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	// A library picture is named by its file name alone; the library itself is in the app.
	libraryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
)

// The language codes the app itself uses for speech of no listed variety.
var reservedLanguageCodes = []string{"und", "other", "unknown"}

// Check reads pack.json at the root of fsys and checks it, and every file it lists, returning each problem found.
func Check(fsys fs.FS) (Pack, []Problem) {
	manifest, problem := readManifest(fsys)
	if problem != nil {
		return Pack{}, []Problem{*problem}
	}
	c := &checker{}
	root, ok := c.object(manifest, ManifestName)
	if !ok {
		return Pack{}, c.problems
	}
	root.path = ""

	format, newer := c.format(root)
	if newer {
		return Pack{Format: format}, c.problems
	}
	pack, listed := c.manifest(root)
	pack.Format = format
	c.files(fsys, pack.Files, listed)
	return pack, c.problems
}

func readManifest(fsys fs.FS) (any, *Problem) {
	file, err := fsys.Open(ManifestName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &Problem{ManifestName, "missing from the top of the pack"}
	}
	if err != nil {
		return nil, &Problem{ManifestName, "cannot be read"}
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, ManifestLimit+1))
	if err != nil {
		return nil, &Problem{ManifestName, "cannot be read"}
	}
	if len(content) > ManifestLimit {
		return nil, &Problem{ManifestName, "is larger than 2 MiB"}
	}
	// encoding/json would replace invalid UTF-8 rather than refuse it, as the app does.
	if !utf8.Valid(content) {
		return nil, &Problem{ManifestName, "is not valid UTF-8"}
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.UseNumber()
	var manifest any
	if err := decoder.Decode(&manifest); err != nil {
		return nil, &Problem{ManifestName, "is not JSON: " + err.Error()}
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, &Problem{ManifestName, "holds more than one JSON value"}
	}
	return manifest, nil
}

// format reads the format first, and reports a newer one alone, as the rest of such a pack may follow other rules.
func (c *checker) format(root object) (int, bool) {
	format, ok := root.integer("format")
	if !ok {
		return 0, false
	}
	if format > newestFormat {
		c.problems = []Problem{{"format", fmt.Sprintf("format %d is newer than format %d, the newest this server reads; update rlp-backend", format, newestFormat)}}
		return int(format), true
	}
	if format < newestFormat {
		c.add("format", "expected %d", newestFormat)
	}
	return int(format), false
}

// declared holds what the rest of the pack may refer to.
type declared struct {
	listed    map[string]bool
	languages []string
	scripts   []string
	sources   []string
	regions   []string
}

func (c *checker) manifest(root object) (Pack, map[string]bool) {
	var pack Pack
	if id, ok := root.text("id"); ok {
		if idPattern.MatchString(id) {
			pack.ID = id
		} else {
			c.add("id", "expected 1 to 64 lower-case letters, digits and hyphens, starting with a letter or digit")
		}
	}
	if version, ok := root.text("version"); ok {
		if utf8.RuneCountInString(version) <= versionLimit {
			pack.Version = version
		} else {
			c.add("version", "expected at most %d characters", versionLimit)
		}
	}
	pack.Name, _ = root.text("name")

	var names declared
	pack.Files, names.listed = c.listing(root)
	names.languages = c.languages(root)
	names.scripts = c.scripts(root, names.listed)
	names.sources = c.sources(root)
	names.regions = c.regions(root)
	if explanation, ok := root.object("consent_explanation"); ok {
		pack.ConsentVersion = c.consentExplanation(explanation, names)
	}
	c.models(root, names)
	topics := c.topics(root, names)
	c.badges(root, names)
	c.prompts(root, names, topics)
	return pack, names.listed
}

func (c *checker) listing(root object) ([]File, map[string]bool) {
	entries, _ := root.list("files")
	listed := map[string]bool{}
	var files []File
	var total int64
	for _, entry := range entries {
		path, pathOK := entry.text("path")
		if pathOK && !isPath(path) {
			c.add(entry.at("path"), "%s is not a lower-case relative path of letters, digits, dots, hyphens and underscores", path)
			pathOK = false
		}
		if pathOK && path == ManifestName {
			c.add(entry.at("path"), "pack.json lists itself")
			pathOK = false
		}
		if pathOK && listed[path] {
			c.add(entry.at("path"), "%s is listed twice", path)
			pathOK = false
		}
		size, sizeOK := entry.integer("bytes")
		if sizeOK && size <= 0 {
			c.add(entry.at("bytes"), "expected a positive size")
			sizeOK = false
		}
		// Refuse a file over the limit before adding it, so that the total cannot wrap around.
		if sizeOK && size > FilesLimit {
			c.add(entry.at("bytes"), "the file holds more than 64 MiB")
			sizeOK = false
		}
		checksum, checksumOK := checksum(entry)
		if !pathOK || !sizeOK || !checksumOK {
			continue
		}
		listed[path] = true
		total += size
		files = append(files, File{Path: path, Bytes: size, SHA256: checksum})
	}
	if total > FilesLimit {
		c.add("files", "the files add up to more than 64 MiB")
	}
	return files, listed
}

func isPath(path string) bool {
	return pathPattern.MatchString(path) && !slices.Contains(strings.Split(path, "/"), "..")
}

func checksum(entry object) (string, bool) {
	text, ok := entry.text("sha256")
	if ok && !sha256Pattern.MatchString(text) {
		entry.checker.add(entry.at("sha256"), "expected 64 lower-case hex digits")
		return "", false
	}
	return text, ok
}

// listedPath reads a path that must be one of the listed files.
func (o object) listedPath(key string, listed map[string]bool) {
	path, ok := o.text(key)
	if ok && !listed[path] {
		o.checker.add(o.at(key), "%s is not listed in files", path)
	}
}

func (c *checker) languages(root object) []string {
	entries, ok := root.list("languages")
	if ok && len(entries) == 0 {
		c.add("languages", "a pack needs at least one language")
	}
	var codes []string
	for _, entry := range entries {
		code, ok := entry.text("code")
		entry.text("name")
		if ok && slices.Contains(reservedLanguageCodes, code) {
			c.add(entry.at("code"), "%s is reserved for speech of no listed variety", code)
		}
		codes = append(codes, code)
	}
	return codes
}

func (c *checker) scripts(root object, listed map[string]bool) []string {
	entries, ok := root.list("scripts")
	if ok && len(entries) == 0 {
		c.add("scripts", "a pack needs at least one script")
	}
	var codes []string
	for _, entry := range entries {
		code, _ := entry.text("code")
		codes = append(codes, code)
		entry.optionalText("name")
		font, ok := entry.optionalObject("font")
		if !ok {
			continue
		}
		font.text("name")
		files, ok := font.strings("files")
		if ok && len(files) == 0 {
			c.add(font.at("files"), "a font needs at least one file")
		}
		for index, path := range files {
			if !listed[path] {
				c.add(fmt.Sprintf("%s[%d]", font.at("files"), index), "%s is not listed in files", path)
			}
		}
		font.listedPath("licence", listed)
	}
	return codes
}

func (c *checker) sources(root object) []string {
	var ids []string
	for _, entry := range root.optionalList("sources") {
		id, ok := entry.text("id")
		if ok && slices.Contains(ids, id) {
			c.add(entry.at("id"), "source id %s is used twice", id)
		}
		ids = append(ids, id)
		entry.text("name")
		entry.text("licence")
		entry.optionalText("url")
		entry.optionalText("attribution")
	}
	return ids
}

func (c *checker) regions(root object) []string {
	var codes []string
	for _, entry := range root.optionalList("regions") {
		code, ok := entry.text("code")
		entry.text("name")
		if !ok {
			continue
		}
		if !regionPattern.MatchString(code) {
			c.add(entry.at("code"), "country code %s is not two capital letters", code)
		}
		if slices.Contains(codes, code) {
			c.add(entry.at("code"), "country %s is listed twice", code)
		}
		codes = append(codes, code)
	}
	return codes
}

func (c *checker) consentExplanation(explanation object, names declared) string {
	version, ok := explanation.text("version")
	if ok && utf8.RuneCountInString(version) > versionLimit {
		c.add(explanation.at("version"), "expected at most %d characters", versionLimit)
		ok = false
	}
	if ok && strings.TrimSpace(version) != version {
		c.add(explanation.at("version"), "expected no space before or after")
		ok = false
	}
	placeholder := explanation.optionalBoolean("placeholder")
	explanation.text("english")
	var translations map[string]object
	if explanation.present("languages") {
		translations = explanation.objectMap("languages")
	}
	for _, code := range sortedKeys(translations) {
		translation := translations[code]
		if !slices.Contains(names.languages, code) {
			c.add(translation.path, "names undeclared language %s", code)
		}
		translation.text("text")
		switch {
		case translation.present("audio"):
			translation.listedPath("audio", names.listed)
		case !placeholder:
			c.add(translation.at("audio"), "only a placeholder may leave out audio")
		}
	}
	for _, code := range names.languages {
		if _, explained := translations[code]; code != "" && !explained && !placeholder {
			c.add(explanation.at("languages"), "has nothing in %s", code)
		}
	}
	if !ok {
		return ""
	}
	return version
}

func (c *checker) models(root object, names declared) {
	entries, _ := root.list("asr_models")
	for _, entry := range entries {
		entry.text("id")
		languages, _ := entry.strings("languages")
		for _, code := range languages {
			if !slices.Contains(names.languages, code) {
				c.add(entry.path, "names undeclared language %s", code)
			}
		}
		entry.text("url")
		files, _ := entry.list("files")
		for _, file := range files {
			file.text("name")
			if size, ok := file.integer("bytes"); ok && size <= 0 {
				c.add(file.at("bytes"), "expected a positive size")
			}
			checksum(file)
		}
		entry.text("licence")
		entry.integer("size_mb")
	}
}

// topics returns the path of each topic by id.
func (c *checker) topics(root object, names declared) map[string]string {
	entries, ok := root.list("topics")
	if ok && len(entries) == 0 {
		c.add("topics", "a pack needs at least one topic")
	}
	topics := map[string]string{}
	for _, entry := range entries {
		id, ok := entry.text("id")
		if ok {
			if _, seen := topics[id]; seen {
				c.add(entry.at("id"), "topic id %s is used twice", id)
			}
			entry.path = fmt.Sprintf("topics[%s]", id)
			topics[id] = entry.path
		}
		entry.text("english")
		entry.optionalText("icon")
		c.scriptsUsed(entry, entry.optionalTextMap("text"), names)
	}
	return topics
}

func (c *checker) scriptsUsed(entry object, text map[string]string, names declared) {
	for _, script := range sortedKeys(text) {
		if !slices.Contains(names.scripts, script) {
			c.add(entry.at("text"), "uses undeclared script %s", script)
		}
	}
}

func (c *checker) badges(root object, names declared) {
	for _, badge := range root.optionalList("badges") {
		c.picture(badge, names)
	}
	if completion, ok := root.optionalObject("completion_badge"); ok {
		c.picture(completion, names)
	}
}

// picture checks a picture from the app's library, or one of the pack's own files with its source and credit.
func (c *checker) picture(picture object, names declared) {
	library, file := picture.present("library"), picture.present("file")
	switch {
	case library && file:
		c.add(picture.path, "expected one of library and file, not both")
	case library:
		if name, ok := picture.text("library"); ok && !libraryPattern.MatchString(name) {
			c.add(picture.at("library"), "%s is not a library file name", name)
		}
	case file:
		picture.listedPath("file", names.listed)
		if source, ok := picture.text("source"); ok && !slices.Contains(names.sources, source) {
			c.add(picture.at("source"), "%s is not one of the pack's sources", source)
		}
		picture.text("credit")
	default:
		c.add(picture.path, "expected a library picture or a file")
	}
}

func (c *checker) prompts(root object, names declared, topics map[string]string) {
	entries, _ := root.list("prompts")
	seen := map[string]bool{}
	used := map[string]bool{}
	for _, entry := range entries {
		if id, ok := entry.text("id"); ok {
			if seen[id] {
				c.add(entry.at("id"), "prompt id %s is used twice", id)
			}
			seen[id] = true
			entry.path = fmt.Sprintf("prompts[%s]", id)
		}
		if topic, ok := entry.text("topic"); ok {
			used[topic] = true
			if _, declared := topics[topic]; !declared {
				c.add(entry.at("topic"), "names undeclared topic %s", topic)
			}
		}
		entry.text("english")
		text, _ := entry.textMap("text")
		c.scriptsUsed(entry, text, names)
		if regions, ok := entry.optionalStrings("regions"); ok {
			if len(regions) == 0 {
				c.add(entry.at("regions"), "lists no countries; leave regions out to suit any country")
			}
			for _, code := range regions {
				if !slices.Contains(names.regions, code) {
					c.add(entry.at("regions"), "is for undeclared country %s", code)
				}
			}
		}
		entry.optionalStrings("keywords")
		if picture, ok := entry.optionalObject("picture"); ok {
			c.picture(picture, names)
		}
	}
	for _, id := range sortedKeys(topics) {
		if !used[id] {
			c.add(topics[id], "has no prompts")
		}
	}
}

// files checks that each listed file is present with its size and checksum, and that nothing else is in the pack.
func (c *checker) files(fsys fs.FS, files []File, listed map[string]bool) {
	for _, file := range files {
		c.file(fsys, file)
	}
	unlisted := 0
	fs.WalkDir(fsys, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			unlisted++
			return nil
		}
		if !entry.IsDir() && path != ManifestName && !listed[path] {
			unlisted++
		}
		return nil
	})
	// An unlisted file may be anything, such as a recording zipped by mistake, so its name is never repeated.
	switch unlisted {
	case 0:
	case 1:
		c.add("files", "1 file in the pack is not listed in files; remove it")
	default:
		c.add("files", "%d files in the pack are not listed in files; remove them", unlisted)
	}
}

func (c *checker) file(fsys fs.FS, file File) {
	opened, err := fsys.Open(file.Path)
	if errors.Is(err, fs.ErrNotExist) {
		c.add(file.Path, "is listed but missing")
		return
	}
	if err != nil {
		c.add(file.Path, "cannot be read")
		return
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.add(file.Path, "is not a plain file")
		return
	}
	if info.Size() != file.Bytes {
		c.add(file.Path, "holds %d bytes, not the %d listed", info.Size(), file.Bytes)
		return
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, opened); err != nil {
		c.add(file.Path, "cannot be read")
		return
	}
	if hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		c.add(file.Path, "does not match its listed sha256")
	}
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
