package pack

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// checker collects every problem in a pack rather than stopping at the first.
type checker struct {
	problems []Problem
}

func (c *checker) add(where, format string, arguments ...any) {
	c.problems = append(c.problems, Problem{Where: where, Message: fmt.Sprintf(format, arguments...)})
}

// object reads typed fields from decoded JSON, adding a problem that names the field for each fault.
type object struct {
	checker *checker
	path    string
	fields  map[string]any
}

func (o object) at(key string) string {
	if o.path == "" {
		return key
	}
	return o.path + "." + key
}

func (c *checker) object(value any, path string) (object, bool) {
	fields, ok := value.(map[string]any)
	if !ok {
		c.add(path, "expected an object")
		return object{}, false
	}
	return object{checker: c, path: path, fields: fields}, true
}

func (o object) present(key string) bool {
	return o.fields[key] != nil
}

func (o object) text(key string) (string, bool) {
	value, ok := o.fields[key].(string)
	if !ok || trim(value) == "" {
		o.checker.add(o.at(key), "expected non-empty text")
		return "", false
	}
	return value, true
}

// trim removes what Dart's String.trim removes: Unicode White_Space and U+FEFF.
func trim(text string) string {
	return strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

func (o object) optionalText(key string) (string, bool) {
	if !o.present(key) {
		return "", true
	}
	return o.text(key)
}

var wholeNumber = regexp.MustCompile(`^-?[0-9]+$`)

func (o object) integer(key string) (int64, bool) {
	number, ok := o.fields[key].(json.Number)
	if ok && wholeNumber.MatchString(number.String()) {
		if value, err := number.Int64(); err == nil {
			return value, true
		}
	}
	o.checker.add(o.at(key), "expected a whole number")
	return 0, false
}

func (o object) optionalBoolean(key string) bool {
	if !o.present(key) {
		return false
	}
	value, ok := o.fields[key].(bool)
	if !ok {
		o.checker.add(o.at(key), "expected true or false")
	}
	return value
}

func (o object) object(key string) (object, bool) {
	return o.checker.object(o.fields[key], o.at(key))
}

func (o object) optionalObject(key string) (object, bool) {
	if !o.present(key) {
		return object{}, false
	}
	return o.object(key)
}

// list returns the objects in a list, leaving out any that is not an object.
func (o object) list(key string) ([]object, bool) {
	values, ok := o.fields[key].([]any)
	if !ok {
		o.checker.add(o.at(key), "expected a list")
		return nil, false
	}
	var objects []object
	for index, value := range values {
		if element, ok := o.checker.object(value, fmt.Sprintf("%s[%d]", o.at(key), index)); ok {
			objects = append(objects, element)
		}
	}
	return objects, true
}

func (o object) optionalList(key string) []object {
	if !o.present(key) {
		return nil
	}
	objects, _ := o.list(key)
	return objects
}

func (o object) strings(key string) ([]string, bool) {
	values, ok := o.fields[key].([]any)
	texts := make([]string, 0, len(values))
	for _, value := range values {
		text, isText := value.(string)
		ok = ok && isText
		texts = append(texts, text)
	}
	if !ok {
		o.checker.add(o.at(key), "expected a list of text")
		return nil, false
	}
	return texts, true
}

func (o object) optionalStrings(key string) ([]string, bool) {
	if !o.present(key) {
		return nil, false
	}
	return o.strings(key)
}

func (o object) textMap(key string) (map[string]string, bool) {
	values, ok := o.fields[key].(map[string]any)
	texts := map[string]string{}
	for name, value := range values {
		text, isText := value.(string)
		ok = ok && isText
		texts[name] = text
	}
	if !ok {
		o.checker.add(o.at(key), "expected an object of text")
		return nil, false
	}
	return texts, true
}

func (o object) optionalTextMap(key string) map[string]string {
	if !o.present(key) {
		return nil
	}
	texts, _ := o.textMap(key)
	return texts
}

// objectMap returns the objects keyed by name, leaving out any that is not an object.
func (o object) objectMap(key string) map[string]object {
	values, ok := o.fields[key].(map[string]any)
	if !ok {
		o.checker.add(o.at(key), "expected an object")
		return nil
	}
	objects := map[string]object{}
	for name, value := range values {
		if element, ok := o.checker.object(value, o.at(key)+"."+name); ok {
			objects[name] = element
		}
	}
	return objects
}
