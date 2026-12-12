package wire

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These tests diff the pure-Go codec (used on js/wasm) against encoding/json
// (used natively) so the two sides of an RPC always agree.

type diffInner struct {
	A int    `json:"a"`
	B string `json:"b,omitempty"`
}

type diffEmbedded struct {
	EmbeddedName string
	Shadowed     string `json:"shadowed"`
}

type diffKey string

type diffTextKey struct{ v string }

func (k diffTextKey) MarshalText() ([]byte, error) { return []byte("k:" + k.v), nil }
func (k *diffTextKey) UnmarshalText(b []byte) error {
	k.v = strings.TrimPrefix(string(b), "k:")
	return nil
}

type diffAll struct {
	diffEmbedded
	Shadowed   string              `json:"shadowed"` // shallower field wins
	Bool       bool                `json:"bool"`
	Int        int                 `json:"int"`
	I8         int8                `json:"i8"`
	I64        int64               `json:"i64"`
	U64        uint64              `json:"u64"`
	F32        float32             `json:"f32"`
	F64        float64             `json:"f64"`
	Tiny       float64             `json:"tiny"`
	Huge       float64             `json:"huge"`
	Str        string              `json:"str"`
	Bytes      []byte              `json:"bytes"`
	NilBytes   []byte              `json:"nilBytes"`
	ByteArr    [3]byte             `json:"byteArr"`
	Slice      []diffInner         `json:"slice"`
	NilSlice   []int               `json:"nilSlice"`
	EmptyOmit  []int               `json:"emptyOmit,omitempty"`
	MapOmit    map[string]int      `json:"mapOmit,omitempty"`
	Map        map[string]int      `json:"map"`
	IntMap     map[int]string      `json:"intMap"`
	NamedMap   map[diffKey]bool    `json:"namedMap"`
	TextMap    map[diffTextKey]int `json:"textMap"`
	Ptr        *diffInner          `json:"ptr"`
	NilPtr     *diffInner          `json:"nilPtr"`
	Any        any                 `json:"any"`
	Time       time.Time           `json:"time"`
	TimeZero   time.Time           `json:"timeZero,omitzero"`
	TimeOmit   time.Time           `json:"timeOmit,omitempty"` // structs never "empty"
	Raw        RawMessage          `json:"raw"`
	QInt       int64               `json:"qint,string"`
	QBool      bool                `json:"qbool,string"`
	QStr       string              `json:"qstr,string"`
	QPtr       *int                `json:"qptr,string"`
	NoTag      string
	Skip       string `json:"-"`
	Dash       string `json:"-,"`
	unexported string
}

func sampleDiff() diffAll {
	seven := 7
	return diffAll{
		diffEmbedded: diffEmbedded{EmbeddedName: "emb", Shadowed: "deep"},
		Shadowed:     "shallow",
		Bool:         true,
		Int:          -42,
		I8:           -8,
		I64:          1234567890123456789,
		U64:          math.MaxUint64,
		F32:          3.14,
		F64:          1.0 / 3.0,
		Tiny:         1e-9,
		Huge:         1e22,
		Str:          "quote\" slash\\ nl\n tab\t <b>&amp; \u2028 \x01 caf\u00e9 \U0001F600",
		Bytes:        []byte("hello-bytes"),
		ByteArr:      [3]byte{1, 2, 3},
		Slice:        []diffInner{{A: 1, B: "x"}, {A: 2}},
		EmptyOmit:    []int{},
		MapOmit:      map[string]int{},
		Map:          map[string]int{"z": 1, "a": 2, "m": 3},
		IntMap:       map[int]string{10: "ten", -1: "neg", 2: "two"},
		NamedMap:     map[diffKey]bool{"b": true, "a": false},
		TextMap:      map[diffTextKey]int{{"x"}: 1},
		Ptr:          &diffInner{A: 9},
		Any:          map[string]any{"n": 1.5, "s": "x", "l": []any{true, nil}},
		Time:         time.Date(2026, 12, 11, 17, 0, 0, 123, time.UTC),
		Raw:          RawMessage(`{ "ok" : [1, 2] }`),
		QInt:         math.MaxInt64,
		QBool:        true,
		QStr:         `he said "hi"`,
		QPtr:         &seven,
		NoTag:        "plain",
		Skip:         "skipped",
		Dash:         "dash",
		unexported:   "hidden",
	}
}

func TestEncodeMatchesEncodingJSON(t *testing.T) {
	cases := map[string]any{
		"all":       sampleDiff(),
		"ptr":       &diffInner{A: 1},
		"nil":       nil,
		"nilMap":    map[string]int(nil),
		"emptyList": []string{},
		"floats":    []float64{0, -0.0, 1, 1.5, 1e20, 1e21, 123456789, 0.000001, 0.0000001, math.MaxFloat64, math.SmallestNonzeroFloat64},
		"f32":       []float32{0.1, 1e-7, 16777216},
		"string":    "bad utf8 \xff\xfe end",
		"anySlice":  []any{1, "two", nil, map[string]any{"x": []int{1}}},
	}
	for name, v := range cases {
		t.Run(name, func(t *testing.T) {
			want, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			got, err := encode(v)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("encode mismatch\n got: %s\nwant: %s", got, want)
			}
		})
	}
}

func TestDecodeMatchesEncodingJSON(t *testing.T) {
	src, err := json.Marshal(sampleDiff())
	if err != nil {
		t.Fatal(err)
	}
	var want, got diffAll
	if err := json.Unmarshal(src, &want); err != nil {
		t.Fatal(err)
	}
	if err := decode(src, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decode mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func TestDecodeInputsMatchEncodingJSON(t *testing.T) {
	// Each input decodes into a fresh value of each target type; results and
	// error-ness must agree with encoding/json.
	type nested struct {
		Tags   []string       `json:"tags"`
		Labels map[string]int `json:"labels"`
		Note   *string        `json:"note"`
		N      int            `json:"n"`
		ID     int64          `json:"id,string"`
		Raw    RawMessage     `json:"raw"`
		Inner  *diffInner     `json:"inner"`
		Arr    [2]int         `json:"arr"`
		Iface  any            `json:"iface"`
	}
	inputs := []string{
		`{"tags":null,"labels":null,"note":null,"raw":null,"inner":null,"iface":null}`,
		`{"TAGS":["a"],"Labels":{"x":1},"note":"hi","N":3}`,
		`{"id":"99"}`,
		`{"id":"-9223372036854775808"}`,
		`{"id":99}`,
		`{"id":"abc"}`,
		`{"n":"oops"}`,
		`{"n":1.5}`,
		`{"n":1e2}`,
		`{"n":99999999999999999999}`,
		`{"tags":"nope"}`,
		`{"labels":[1]}`,
		`{"arr":[1,2,3]}`,
		`{"arr":[1]}`,
		`{"raw":{"a": [1, {"b":null}]}}`,
		`{"iface":{"a":[1,"x",true,null]}}`,
		`{"unknown":{"deep":[1,2,{"x":"y"}]},"n":5}`,
		`{"note":"esc \u00e9 \ud83d\ude00 \ud800 \/ \b\f\n\r\t"}`,
		` { "n" : 1 } `,
		`{"n":1}x`,
		`{"n":}`,
		`{"n":1,}`,
		`[1,2]`,
		`"str"`,
		`null`,
		``,
		`{"n":01}`,
		`{"n":-}`,
		`{"note":"unterminated}`,
	}
	for _, in := range inputs {
		t.Run(in, func(t *testing.T) {
			prev := "existing"
			seed := func() nested {
				return nested{Tags: []string{"old"}, Labels: map[string]int{"a": 1}, Note: &prev, Inner: &diffInner{A: 5}, Arr: [2]int{7, 8}}
			}
			want, got := seed(), seed()
			wantErr := json.Unmarshal([]byte(in), &want)
			gotErr := decode([]byte(in), &got)
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("error mismatch: encoding/json=%v wire=%v", wantErr, gotErr)
			}
			if wantErr == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("value mismatch\n got: %+v\nwant: %+v", got, want)
			}
		})
	}
}

func TestBase64RoundTrip(t *testing.T) {
	for n := range 10 {
		src := []byte("abcdefghij")[:n]
		enc := appendBase64(nil, src)
		std, _ := json.Marshal(src)
		if `"`+string(enc)+`"` != string(std) {
			t.Fatalf("encode %q: got %s want %s", src, enc, std)
		}
		dec, err := decodeBase64(string(enc))
		if err != nil || !bytes.Equal(dec, src) {
			t.Fatalf("decode %s: got %q, %v", enc, dec, err)
		}
	}
	for _, bad := range []string{"a", "ab=", "abc==", "ab=c", "a$cd"} {
		if _, err := decodeBase64(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestDecodeRejectsExcessiveNesting(t *testing.T) {
	nested := func(depth int, open, close string) []byte {
		return []byte(strings.Repeat(open, depth) + strings.Repeat(close, depth))
	}
	// At the limit: decodes into any and validates.
	var ok any
	if err := decode(nested(maxDepth, "[", "]"), &ok); err != nil {
		t.Fatalf("depth %d: %v", maxDepth, err)
	}
	for _, tc := range []struct{ open, close string }{
		{"[", "]"},
		{`{"a":`, "}"},
	} {
		// One level past the limit fails validation before anything is
		// populated.
		src := nested(maxDepth+1, tc.open, tc.close)
		var v any
		err := decode(src, &v)
		if err == nil || !strings.Contains(err.Error(), "exceeded max depth") {
			t.Fatalf("depth %d %s: err = %v, want max depth error", maxDepth+1, tc.open, err)
		}
		if validJSON(src) {
			t.Fatalf("validJSON accepted depth %d", maxDepth+1)
		}
	}
	// A huge unterminated payload stops at the limit instead of recursing.
	huge := []byte(strings.Repeat("[", 10_000_000))
	var v []any
	if err := decode(huge, &v); err == nil {
		t.Fatal("expected error for 10M open brackets")
	}
}
