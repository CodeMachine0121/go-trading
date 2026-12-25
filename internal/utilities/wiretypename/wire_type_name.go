// Package wiretypename keeps the package names of our types as error texts have always shown them. Go writes the package
// and name of a type into what it says about unreadable JSON, and the interpreter does the same for a broken script. Those
// texts are read outside this program, so the folder a type lives in must not show in them.
package wiretypename

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
)

// The packages a text says our types stand in, wherever they stand now.
const (
	Models           = "models"
	AssistantQueries = "assistantqueries"
	MarketData       = "marketdata"
	valueObjects     = "vo"
)

const ownModule = "github.com/CodeMachine0121/go-trading/"

// keptNameError says what its cause says, with the package names an answer has always shown.
type keptNameError struct {
	text  string
	cause error
}

func (e keptNameError) Error() string { return e.text }

func (e keptNameError) Unwrap() error { return e.cause }

// Keep returns err with the package names an answer has always shown. label is the package the type stood in; a type
// whose name ends in Vo stood in vo. An error that names none of our types is returned as it is.
func Keep(err error, label string) error {
	typeError, found := errors.AsType[*json.UnmarshalTypeError](err)
	if !found || typeError.Type == nil {
		return err
	}

	// The type is the last thing named, so a field that happens to spell the same words in front of it is left alone.
	said, shown := typeError.Error(), " of type "+typeError.Type.String()
	position := strings.LastIndex(said, shown)
	if position < 0 {
		return err
	}
	kept := said[:position] + " of type " + shownName(typeError.Type, label) + said[position+len(shown):]
	if kept == said {
		return err
	}

	return keptNameError{text: strings.Replace(err.Error(), said, kept, 1), cause: err}
}

// shownName is what reflect calls the type, with the kept package name for a type of ours.
func shownName(named reflect.Type, label string) string {
	switch {
	case named.Name() == "" && named.Kind() == reflect.Slice:
		return "[]" + shownName(named.Elem(), label)
	case named.Name() == "" && named.Kind() == reflect.Pointer:
		return "*" + shownName(named.Elem(), label)
	case named.Name() == "" && named.Kind() == reflect.Map:
		return "map[" + shownName(named.Key(), label) + "]" + shownName(named.Elem(), label)
	case !strings.HasPrefix(named.PkgPath(), ownModule):
		return named.String()
	case strings.HasSuffix(named.Name(), "Vo"):
		return valueObjects + "." + named.Name()
	default:
		return label + "." + named.Name()
	}
}

// KeepInScript returns what is said about a script with the given types shown in vo, where a script's author has always
// seen them. A type the script declares itself is left alone, also when it has the same name.
func KeepInScript(text string, scriptTypes ...reflect.Type) string {
	for _, scriptType := range scriptTypes {
		shown := regexp.MustCompile(`(^|[^\w.])` + regexp.QuoteMeta(scriptType.String()) + `\b`)
		text = shown.ReplaceAllString(text, "${1}"+valueObjects+"."+scriptType.Name())
	}

	return text
}
