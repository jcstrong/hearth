package api

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

//go:embed testdata/contract/*.json
var contractFS embed.FS

// shapeOpts are the per-fixture exceptions of testdata/contract/optional.json.
type shapeOpts struct {
	Optional []string `json:"optional"`
	Nullable []string `json:"nullable"`
}

// jsonValue decodes with UseNumber so numbers stay exact tokens; the shape
// check only compares types.
func jsonValue(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// typeName is one of null, boolean, number, string, array, object.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func childPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// shapeCompare walks fixture and actual and appends one entry
// per problem ("<path>: <what>"). Rules:
//   - object keys of the actual that are neither in the fixture nor optional
//     are "unknown fields"; fixture keys missing from the actual are problems
//     unless optional;
//   - a key listed in optional but absent from the fixture may appear in the
//     actual, only checked to be non-null;
//   - arrays: an empty fixture array skips the elements, otherwise every
//     element compares against the fixture's first, path + "[]";
//   - scalars compare by type; an actual null needs the path in nullable.
func shapeCompare(path string, fixture, actual any, opts shapeOpts, probs *[]string) {
	if actual == nil {
		if fixture != nil && !slices.Contains(opts.Nullable, path) {
			*probs = append(*probs, fmt.Sprintf("%s: is null but the fixture has %s", pathOrRoot(path), typeName(fixture)))
		}
		return
	}
	if fixture == nil {
		*probs = append(*probs, fmt.Sprintf("%s: fixture is null but the actual is %s", pathOrRoot(path), typeName(actual)))
		return
	}
	tf, ta := typeName(fixture), typeName(actual)
	if tf != ta {
		*probs = append(*probs, fmt.Sprintf("%s: type %s, fixture has %s", pathOrRoot(path), ta, tf))
		return
	}
	switch tf {
	case "object":
		fm := fixture.(map[string]any)
		am := actual.(map[string]any)
		for k, fv := range fm {
			cp := childPath(path, k)
			av, ok := am[k]
			if !ok {
				if !slices.Contains(opts.Optional, cp) {
					*probs = append(*probs, fmt.Sprintf("%s: missing in the actual", cp))
				}
				continue
			}
			shapeCompare(cp, fv, av, opts, probs)
		}
		for k, av := range am {
			cp := childPath(path, k)
			if _, ok := fm[k]; ok {
				continue
			}
			if slices.Contains(opts.Optional, cp) {
				if av == nil {
					*probs = append(*probs, fmt.Sprintf("%s: optional key is null", cp))
				}
				continue
			}
			*probs = append(*probs, fmt.Sprintf("%s: unknown field (not in the fixture)", cp))
		}
	case "array":
		fa := fixture.([]any)
		aa := actual.([]any)
		if len(fa) == 0 {
			return // an empty fixture array does not constrain the elements
		}
		ep := path + "[]"
		for _, av := range aa {
			shapeCompare(ep, fa[0], av, opts, probs)
		}
	}
}

func pathOrRoot(path string) string {
	if path == "" {
		return "<root>"
	}
	return path
}

// checkShape compares the actual response body against the contract fixture
// name and reports every mismatch with t.Errorf.
func checkShape(t *testing.T, name string, actual []byte) {
	t.Helper()
	fixtureRaw, err := contractFS.ReadFile("testdata/contract/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	optsRaw, err := contractFS.ReadFile("testdata/contract/optional.json")
	if err != nil {
		t.Fatalf("read optional.json: %v", err)
	}
	var opts map[string]shapeOpts
	if err := json.Unmarshal(optsRaw, &opts); err != nil {
		t.Fatalf("parse optional.json: %v", err)
	}
	fixture, err := jsonValue(fixtureRaw)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	actualV, err := jsonValue(actual)
	if err != nil {
		t.Fatalf("parse actual response for %s: %v\n%s", name, err, actual)
	}
	var probs []string
	shapeCompare("", fixture, actualV, opts[name], &probs)
	for _, p := range probs {
		t.Errorf("%s: %s", name, p)
	}
}

func TestCheckShapeSelf(t *testing.T) {
	fixture := []byte(`{"req":1,"opt_present":"x","nullable":5,"arr":[{"t":"a"}],"empty":[]}`)
	opts := shapeOpts{
		Optional: []string{"opt_present", "only_opt"},
		Nullable: []string{"nullable"},
	}
	run := func(actual string) []string {
		var probs []string
		v, err := jsonValue([]byte(actual))
		if err != nil {
			t.Fatal(err)
		}
		fx, err := jsonValue(fixture)
		if err != nil {
			t.Fatal(err)
		}
		shapeCompare("", fx, v, opts, &probs)
		return probs
	}
	cases := []struct {
		name   string
		actual string
		want   int
	}{
		{"required key missing", `{"opt_present":"x","nullable":5,"arr":[],"empty":[]}`, 1},
		{"unknown field", `{"req":1,"opt_present":"x","nullable":5,"arr":[],"empty":[],"extra":1}`, 1},
		{"type mismatch", `{"req":"1","opt_present":"x","nullable":5,"arr":[],"empty":[]}`, 1},
		{"optional key missing", `{"req":1,"nullable":5,"arr":[],"empty":[]}`, 0},
		{"optional-only key appears", `{"req":1,"opt_present":"x","nullable":5,"arr":[],"empty":[],"only_opt":true}`, 0},
		{"optional-only key is null", `{"req":1,"opt_present":"x","nullable":5,"arr":[],"empty":[],"only_opt":null}`, 1},
		{"nullable key is null", `{"req":1,"opt_present":"x","nullable":null,"arr":[],"empty":[]}`, 0},
		{"empty fixture array skips elements", `{"req":1,"opt_present":"x","nullable":5,"arr":[],"empty":[1,2,3]}`, 0},
		{"array element path", `{"req":1,"opt_present":"x","nullable":5,"arr":[{"t":"b"},{"t":1}],"empty":[]}`, 1},
	}
	for _, tc := range cases {
		got := run(tc.actual)
		if len(got) != tc.want {
			t.Errorf("%s: %d problems (%v), want %d", tc.name, len(got), got, tc.want)
		}
	}
}
