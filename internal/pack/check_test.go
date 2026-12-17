package pack

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/packtest"
)

func check(t *testing.T, pack packtest.Pack) (Pack, []Problem) {
	t.Helper()
	return Check(os.DirFS(pack.Directory(t)))
}

func prompt(pack packtest.Pack, index int) map[string]any {
	return pack.Manifest["prompts"].([]any)[index].(map[string]any)
}

func consent(pack packtest.Pack) map[string]any {
	return pack.Manifest["consent_explanation"].(map[string]any)
}

func font(pack packtest.Pack) map[string]any {
	return pack.Manifest["scripts"].([]any)[0].(map[string]any)["font"].(map[string]any)
}

func TestCheckAcceptsAValidPack(t *testing.T) {
	checked, problems := check(t, packtest.Valid())

	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if checked.ID != "made-up" || checked.Version != "2026-12-17" || checked.Format != 1 || checked.ConsentVersion != "made-up-1" || len(checked.Files) != 4 {
		t.Errorf("pack = %+v", checked)
	}
}

func TestCheckRefusesEachBrokenRuleSayingWhich(t *testing.T) {
	cases := map[string]struct {
		change func(pack packtest.Pack)
		want   []string
	}{
		"format missing": {func(p packtest.Pack) { delete(p.Manifest, "format") }, []string{"format"}},
		"format text":    {func(p packtest.Pack) { p.Manifest["format"] = "1" }, []string{"format"}},
		"format 1.5":     {func(p packtest.Pack) { p.Manifest["format"] = 1.5 }, []string{"format"}},
		"format 0":       {func(p packtest.Pack) { p.Manifest["format"] = 0 }, []string{"format"}},
		"id upper case":  {func(p packtest.Pack) { p.Manifest["id"] = "Made-up" }, []string{"id"}},
		"id escapes":     {func(p packtest.Pack) { p.Manifest["id"] = "../x" }, []string{"id"}},
		"id too long":    {func(p packtest.Pack) { p.Manifest["id"] = strings.Repeat("a", 65) }, []string{"id"}},
		"version empty":  {func(p packtest.Pack) { p.Manifest["version"] = " " }, []string{"version"}},
		"version long":   {func(p packtest.Pack) { p.Manifest["version"] = strings.Repeat("é", 65) }, []string{"version"}},
		"name missing":   {func(p packtest.Pack) { delete(p.Manifest, "name") }, []string{"name"}},
		"files missing":  {func(p packtest.Pack) { delete(p.Manifest, "files") }, []string{"files"}},
		"path with ..": {func(p packtest.Pack) {
			p.Manifest["files"] = append(p.Manifest["files"].([]any), map[string]any{"path": "fonts/../x.ttf", "bytes": 1, "sha256": strings.Repeat("0", 64)})
		}, []string{"fonts/../x.ttf"}},
		"leading slash": {func(p packtest.Pack) {
			p.Manifest["files"] = append(p.Manifest["files"].([]any), map[string]any{"path": "/x.ttf", "bytes": 1, "sha256": strings.Repeat("0", 64)})
		}, []string{"/x.ttf"}},
		"upper case path": {func(p packtest.Pack) {
			p.Manifest["files"] = append(p.Manifest["files"].([]any), map[string]any{"path": "fonts/X.ttf", "bytes": 1, "sha256": strings.Repeat("0", 64)})
		}, []string{"fonts/X.ttf"}},
		"pack.json listed": {func(p packtest.Pack) {
			p.Manifest["files"] = append(p.Manifest["files"].([]any), map[string]any{"path": "pack.json", "bytes": 1, "sha256": strings.Repeat("0", 64)})
		}, []string{"pack.json"}},
		"path listed twice": {func(p packtest.Pack) {
			files := p.Manifest["files"].([]any)
			p.Manifest["files"] = append(files, files[0])
		}, []string{"consent/qaa.m4a", "twice"}},
		"bytes zero": {func(p packtest.Pack) {
			p.Manifest["files"].([]any)[0].(map[string]any)["bytes"] = 0
		}, []string{"files[0].bytes"}},
		"sha256 upper case": {func(p packtest.Pack) {
			p.Manifest["files"].([]any)[0].(map[string]any)["sha256"] = strings.Repeat("A", 64)
		}, []string{"files[0].sha256"}},
		"wrong sha256": {func(p packtest.Pack) {
			p.Files["pictures/door.jpg"] = []byte("made-up picture byteZ")
		}, []string{"pictures/door.jpg", "sha256"}},
		"wrong size": {func(p packtest.Pack) {
			p.Files["pictures/door.jpg"] = []byte("made-up picture bytes, longer")
		}, []string{"pictures/door.jpg", "bytes"}},
		"listed file missing": {func(p packtest.Pack) {
			delete(p.Files, "pictures/door.jpg")
		}, []string{"pictures/door.jpg", "missing"}},
		"font named as text": {func(p packtest.Pack) {
			p.Manifest["scripts"].([]any)[0].(map[string]any)["font"] = "MadeUpSans"
		}, []string{"scripts[0].font"}},
		"font file unlisted": {func(p packtest.Pack) {
			font(p)["files"] = []any{"fonts/other.ttf"}
		}, []string{"scripts[0].font.files[0]", "fonts/other.ttf", "not listed"}},
		"font licence unlisted": {func(p packtest.Pack) {
			font(p)["licence"] = "fonts/other.txt"
		}, []string{"scripts[0].font.licence", "fonts/other.txt"}},
		"font without files": {func(p packtest.Pack) {
			font(p)["files"] = []any{}
		}, []string{"scripts[0].font.files"}},
		"consent audio unlisted": {func(p packtest.Pack) {
			consent(p)["languages"].(map[string]any)["qaa"].(map[string]any)["audio"] = "consent/other.m4a"
		}, []string{"consent_explanation.languages.qaa.audio", "consent/other.m4a"}},
		"consent audio left out": {func(p packtest.Pack) {
			delete(consent(p)["languages"].(map[string]any)["qaa"].(map[string]any), "audio")
		}, []string{"consent_explanation.languages.qaa.audio", "placeholder"}},
		"consent explanation missing": {func(p packtest.Pack) {
			delete(p.Manifest, "consent_explanation")
		}, []string{"consent_explanation"}},
		"consent version long": {func(p packtest.Pack) {
			consent(p)["version"] = strings.Repeat("v", 65)
		}, []string{"consent_explanation.version"}},
		"consent version spaced": {func(p packtest.Pack) {
			consent(p)["version"] = " made-up-1"
		}, []string{"consent_explanation.version"}},
		"consent version after a byte order mark": {func(p packtest.Pack) {
			consent(p)["version"] = "\uFEFFmade-up-1"
		}, []string{"consent_explanation.version"}},
		"consent in an undeclared language": {func(p packtest.Pack) {
			consent(p)["languages"].(map[string]any)["qab"] = map[string]any{"text": "Made-up", "audio": "consent/qaa.m4a"}
		}, []string{"qab"}},
		"consent missing a language": {func(p packtest.Pack) {
			p.Manifest["languages"] = append(p.Manifest["languages"].([]any), map[string]any{"code": "qab", "name": "Another"})
		}, []string{"qab"}},
		"no languages":  {func(p packtest.Pack) { p.Manifest["languages"] = []any{} }, []string{"languages"}},
		"reserved code": {func(p packtest.Pack) { p.Manifest["languages"].([]any)[0].(map[string]any)["code"] = "und" }, []string{"und"}},
		"no scripts":    {func(p packtest.Pack) { p.Manifest["scripts"] = []any{} }, []string{"scripts"}},
		"duplicate prompt id": {func(p packtest.Pack) {
			prompt(p, 1)["id"] = "door"
		}, []string{"door", "prompt id"}},
		"duplicate topic id": {func(p packtest.Pack) {
			topics := p.Manifest["topics"].([]any)
			p.Manifest["topics"] = append(topics, topics[0])
		}, []string{"home", "topic id"}},
		"empty topic": {func(p packtest.Pack) {
			p.Manifest["topics"] = append(p.Manifest["topics"].([]any), map[string]any{"id": "shop", "english": "Shop"})
		}, []string{"shop", "no prompts"}},
		"prompt in an undeclared topic": {func(p packtest.Pack) {
			prompt(p, 1)["topic"] = "shop"
		}, []string{"prompts[clock]", "shop"}},
		"prompt in an undeclared script": {func(p packtest.Pack) {
			prompt(p, 1)["text"] = map[string]any{"Latn": "made-up"}
		}, []string{"prompts[clock]", "Latn"}},
		"topic in an undeclared script": {func(p packtest.Pack) {
			p.Manifest["topics"].([]any)[0].(map[string]any)["text"] = map[string]any{"Latn": "made-up"}
		}, []string{"topics[home]", "Latn"}},
		"picture with both": {func(p packtest.Pack) {
			prompt(p, 0)["picture"].(map[string]any)["library"] = "door.jpg"
		}, []string{"prompts[door].picture", "library", "file"}},
		"picture with neither": {func(p packtest.Pack) {
			prompt(p, 1)["picture"] = map[string]any{}
		}, []string{"prompts[clock].picture"}},
		"library picture with a path": {func(p packtest.Pack) {
			prompt(p, 1)["picture"] = map[string]any{"library": "photos/Clock.jpg"}
		}, []string{"prompts[clock].picture.library", "photos/Clock.jpg"}},
		"picture without a credit": {func(p packtest.Pack) {
			delete(prompt(p, 0)["picture"].(map[string]any), "credit")
		}, []string{"prompts[door].picture.credit"}},
		"picture without a source": {func(p packtest.Pack) {
			delete(prompt(p, 0)["picture"].(map[string]any), "source")
		}, []string{"prompts[door].picture.source"}},
		"picture from an unlisted source": {func(p packtest.Pack) {
			prompt(p, 0)["picture"].(map[string]any)["source"] = "elsewhere"
		}, []string{"prompts[door].picture.source", "elsewhere"}},
		"picture file unlisted": {func(p packtest.Pack) {
			prompt(p, 0)["picture"].(map[string]any)["file"] = "pictures/other.jpg"
		}, []string{"prompts[door].picture.file", "pictures/other.jpg"}},
		"badge file unlisted": {func(p packtest.Pack) {
			p.Manifest["badges"] = []any{map[string]any{"file": "badges/star.png", "source": "own-photos", "credit": "Made-up"}}
		}, []string{"badges[0].file", "badges/star.png"}},
		"completion badge without credit": {func(p packtest.Pack) {
			p.Manifest["completion_badge"] = map[string]any{"file": "pictures/door.jpg", "source": "own-photos"}
		}, []string{"completion_badge.credit"}},
		"duplicate source": {func(p packtest.Pack) {
			sources := p.Manifest["sources"].([]any)
			p.Manifest["sources"] = append(sources, sources[0])
		}, []string{"own-photos"}},
		"source without licence": {func(p packtest.Pack) {
			delete(p.Manifest["sources"].([]any)[0].(map[string]any), "licence")
		}, []string{"sources[0].licence"}},
		"bad country": {func(p packtest.Pack) {
			p.Manifest["regions"] = []any{map[string]any{"code": "nz", "name": "Made-up"}}
		}, []string{"nz"}},
		"prompt for an undeclared country": {func(p packtest.Pack) {
			prompt(p, 1)["regions"] = []any{"NZ"}
		}, []string{"prompts[clock]", "NZ"}},
		"prompt for no country": {func(p packtest.Pack) {
			prompt(p, 1)["regions"] = []any{}
		}, []string{"prompts[clock].regions"}},
		"model in an undeclared language": {func(p packtest.Pack) {
			p.Manifest["asr_models"] = []any{map[string]any{"id": "made-up-model", "languages": []any{"qab"}, "url": "https://models.example/m",
				"files": []any{map[string]any{"name": "model.onnx", "bytes": 10, "sha256": strings.Repeat("0", 64)}}, "licence": "MIT", "size_mb": 1}}
		}, []string{"asr_models[0]", "qab"}},
		"model without files": {func(p packtest.Pack) {
			p.Manifest["asr_models"] = []any{map[string]any{"id": "made-up-model", "languages": []any{"qaa"}, "url": "https://models.example/m", "licence": "MIT", "size_mb": 1}}
		}, []string{"asr_models[0].files"}},
		"files over the limit": {func(p packtest.Pack) {
			files := p.Manifest["files"].([]any)
			files[0].(map[string]any)["bytes"] = FilesLimit
		}, []string{"files", "64 MiB"}},
		"sizes that wrap when added": {func(p packtest.Pack) {
			for _, file := range p.Manifest["files"].([]any) {
				file.(map[string]any)["bytes"] = int64(1) << 62
			}
		}, []string{"64 MiB"}},
		"name only a byte order mark": {func(p packtest.Pack) { p.Manifest["name"] = "\uFEFF" }, []string{"name"}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			pack := packtest.Valid()
			test.change(pack)

			_, problems := check(t, pack)

			if !anyProblemSays(problems, test.want...) {
				t.Errorf("problems %v, want one saying %q", problems, test.want)
			}
		})
	}
}

func anyProblemSays(problems []Problem, words ...string) bool {
	for _, problem := range problems {
		text := problem.String()
		found := true
		for _, word := range words {
			found = found && strings.Contains(text, word)
		}
		if found {
			return true
		}
	}
	return false
}

func TestCheckStopsAtANewerFormat(t *testing.T) {
	pack := packtest.Valid()
	pack.Manifest["format"] = 2
	delete(pack.Manifest, "prompts")

	_, problems := check(t, pack)

	if len(problems) != 1 || !strings.Contains(problems[0].String(), "format 2") {
		t.Errorf("problems %v, want only the format", problems)
	}
}

func TestCheckRefusesAnUnlistedFileWithoutNamingIt(t *testing.T) {
	pack := packtest.Valid()
	pack.Files["recordings/spk-0a0b0c.wav"] = []byte("made-up audio")

	_, problems := check(t, pack)

	if !anyProblemSays(problems, "1 file", "not list") {
		t.Errorf("problems %v, want one about an unlisted file", problems)
	}
	for _, problem := range problems {
		if strings.Contains(problem.String(), "spk-0a0b0c") || strings.Contains(problem.String(), "recordings") {
			t.Errorf("problem %q names the unlisted file", problem)
		}
	}
}

func TestCheckAllowsAListedFileNothingNames(t *testing.T) {
	pack := packtest.Valid()
	pack.Files["notes/readme.txt"] = []byte("made-up notes")
	pack.Manifest["files"] = packtest.Listing(pack.Files)

	if _, problems := check(t, pack); len(problems) != 0 {
		t.Errorf("problems: %v", problems)
	}
}

func TestCheckAllowsAPlaceholderWithoutAudioAndUnknownKeys(t *testing.T) {
	pack := packtest.Valid()
	consent(pack)["placeholder"] = true
	consent(pack)["languages"] = map[string]any{}
	pack.Manifest["note"] = "A made-up note"
	prompt(pack, 0)["todo"] = "A made-up todo"

	if _, problems := check(t, pack); len(problems) != 0 {
		t.Errorf("problems: %v", problems)
	}
}

func TestCheckRefusesAMissingOrHugeOrBrokenManifest(t *testing.T) {
	empty := t.TempDir()
	huge := t.TempDir()
	if err := os.WriteFile(filepath.Join(huge, "pack.json"), make([]byte, ManifestLimit+1), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "pack.json"), []byte(`{"format": 1,`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, directory := range map[string]string{"missing": empty, "huge": huge, "broken": broken} {
		t.Run(name, func(t *testing.T) {
			_, problems := Check(os.DirFS(directory))

			if !anyProblemSays(problems, "pack.json") {
				t.Errorf("problems %v, want one about pack.json", problems)
			}
		})
	}
}

func TestCheckRefusesAManifestThatIsNotUTF8(t *testing.T) {
	pack := packtest.Valid()
	pack.Manifest["name"] = "Made-up INVALID"
	directory := t.TempDir()
	content := bytes.Replace(pack.JSON(t), []byte("INVALID"), []byte{0xff}, 1)
	if err := os.WriteFile(filepath.Join(directory, "pack.json"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	_, problems := Check(os.DirFS(directory))

	if len(problems) != 1 || problems[0].Where != "pack.json" {
		t.Errorf("problems %v, want one at pack.json", problems)
	}
}

func TestCheckLeavesOutAnInvalidIDOrVersion(t *testing.T) {
	pack := packtest.Valid()
	pack.Manifest["id"] = "../x"
	pack.Manifest["version"] = strings.Repeat("v", 65)

	checked, _ := check(t, pack)

	if checked.ID != "" || checked.Version != "" {
		t.Errorf("pack = %+v, want no id or version", checked)
	}
}
