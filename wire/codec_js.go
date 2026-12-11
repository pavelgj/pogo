//go:build js && wasm

package wire

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"syscall/js"
)

var (
	jsJSON   = js.Global().Get("JSON")
	jsObject = js.Global().Get("Object")
	jsArray  = js.Global().Get("Array")
	rawType  = reflect.TypeOf(RawMessage(nil))
)

// Marshal encodes v to JSON using the browser's native JSON.stringify, avoiding
// Go's encoding/json (+encoding/json/v2) footprint in TinyGo/WASM bundles.
func Marshal(v any) ([]byte, error) {
	jv, err := toJS(reflect.ValueOf(v))
	if err != nil {
		return nil, err
	}
	return []byte(jsJSON.Call("stringify", jv).String()), nil
}

// Unmarshal decodes JSON bytes into dst using the browser's native JSON.parse.
func Unmarshal(data []byte, dst any) (retErr error) {
	if len(data) == 0 {
		return errors.New("wire: unexpected end of JSON input")
	}
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("wire: Unmarshal target must be a non-nil pointer")
	}
	if rv.Elem().Type() == rawType {
		cp := make(RawMessage, len(data))
		copy(cp, data)
		rv.Elem().Set(reflect.ValueOf(cp))
		return nil
	}

	var parsed js.Value
	var parseErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				parseErr = fmt.Errorf("wire: JSON.parse failed: %v", r)
			}
		}()
		parsed = jsJSON.Call("parse", string(data))
	}()
	if parseErr != nil {
		return parseErr
	}
	return fromJS(parsed, rv.Elem())
}

func toJS(rv reflect.Value) (js.Value, error) {
	if !rv.IsValid() {
		return js.Null(), nil
	}
	if rv.Type() == rawType {
		raw := rv.Bytes()
		if len(raw) == 0 {
			return js.Null(), nil
		}
		return jsJSON.Call("parse", string(raw)), nil
	}
	// Handle pointers/interfaces early so nil values become JSON null before TextMarshaler checks.
	if rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return js.Null(), nil
		}
		if rv.CanInterface() {
			if tm, ok := rv.Interface().(encoding.TextMarshaler); ok {
				b, err := tm.MarshalText()
				if err != nil {
					return js.Undefined(), err
				}
				return js.ValueOf(string(b)), nil
			}
		}
		return toJS(rv.Elem())
	}
	if rv.CanInterface() {
		if tm, ok := rv.Interface().(encoding.TextMarshaler); ok {
			b, err := tm.MarshalText()
			if err != nil {
				return js.Undefined(), err
			}
			return js.ValueOf(string(b)), nil
		}
	}

	switch rv.Kind() {
	case reflect.Bool:
		return js.ValueOf(rv.Bool()), nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return js.ValueOf(rv.Int()), nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return js.ValueOf(float64(rv.Uint())), nil

	case reflect.Float32, reflect.Float64:
		return js.ValueOf(rv.Float()), nil

	case reflect.String:
		return js.ValueOf(rv.String()), nil

	case reflect.Slice, reflect.Array:
		if rv.Kind() == reflect.Slice && rv.IsNil() {
			return js.Null(), nil
		}
		n := rv.Len()
		arr := jsArray.New(n)
		for i := range n {
			elem, err := toJS(rv.Index(i))
			if err != nil {
				return js.Undefined(), err
			}
			arr.SetIndex(i, elem)
		}
		return arr, nil

	case reflect.Map:
		if rv.IsNil() {
			return js.Null(), nil
		}
		obj := jsObject.New()
		iter := rv.MapRange()
		for iter.Next() {
			val, err := toJS(iter.Value())
			if err != nil {
				return js.Undefined(), err
			}
			obj.Set(iter.Key().String(), val)
		}
		return obj, nil

	case reflect.Struct:
		obj := jsObject.New()
		if err := writeStructFields(rv, obj); err != nil {
			return js.Undefined(), err
		}
		return obj, nil

	default:
		return js.Undefined(), fmt.Errorf("wire: unsupported marshal kind %s", rv.Kind())
	}
}

func writeStructFields(rv reflect.Value, obj js.Value) error {
	rt := rv.Type()
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() && !sf.Anonymous {
			continue
		}
		fv := rv.Field(i)
		// Flatten anonymous embedded structs when no explicit json name is set.
		if sf.Anonymous && sf.Tag.Get("json") == "" {
			embedded := fv
			if embedded.Kind() == reflect.Pointer {
				if embedded.IsNil() {
					continue
				}
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				if err := writeStructFields(embedded, obj); err != nil {
					return err
				}
				continue
			}
		}
		if !sf.IsExported() {
			continue
		}
		name, omitEmpty, skip := parseJSONTag(sf)
		if skip {
			continue
		}
		if omitEmpty && fv.IsZero() {
			continue
		}
		val, err := toJS(fv)
		if err != nil {
			return err
		}
		obj.Set(name, val)
	}
	return nil
}

func fromJS(jv js.Value, rv reflect.Value) error {
	if jv.IsNull() || jv.IsUndefined() {
		return nil
	}
	if rv.Type() == rawType {
		s := jsJSON.Call("stringify", jv).String()
		rv.Set(reflect.ValueOf(RawMessage(s)))
		return nil
	}
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			rv.Set(reflect.New(rv.Type().Elem()))
		}
		if jv.Type() == js.TypeString && rv.CanInterface() {
			if tu, ok := rv.Interface().(encoding.TextUnmarshaler); ok {
				return tu.UnmarshalText([]byte(jv.String()))
			}
		}
		return fromJS(jv, rv.Elem())
	}
	if jv.Type() == js.TypeString && rv.CanAddr() && rv.Addr().CanInterface() {
		if tu, ok := rv.Addr().Interface().(encoding.TextUnmarshaler); ok {
			return tu.UnmarshalText([]byte(jv.String()))
		}
	}

	switch rv.Kind() {
	case reflect.Bool:
		if jv.Type() == js.TypeBoolean {
			rv.SetBool(jv.Bool())
		}
		return nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if jv.Type() == js.TypeNumber {
			rv.SetInt(int64(jv.Float()))
		}
		return nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if jv.Type() == js.TypeNumber {
			rv.SetUint(uint64(jv.Float()))
		}
		return nil

	case reflect.Float32, reflect.Float64:
		if jv.Type() == js.TypeNumber {
			rv.SetFloat(jv.Float())
		}
		return nil

	case reflect.String:
		if jv.Type() == js.TypeString {
			rv.SetString(jv.String())
		}
		return nil

	case reflect.Slice:
		n := jv.Length()
		slice := reflect.MakeSlice(rv.Type(), n, n)
		for i := range n {
			if err := fromJS(jv.Index(i), slice.Index(i)); err != nil {
				return err
			}
		}
		rv.Set(slice)
		return nil

	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("wire: map key must be string, got %s", rv.Type().Key())
		}
		keys := jsObject.Call("keys", jv)
		n := keys.Length()
		m := reflect.MakeMapWithSize(rv.Type(), n)
		elemType := rv.Type().Elem()
		for i := range n {
			k := keys.Index(i).String()
			ev := reflect.New(elemType).Elem()
			if err := fromJS(jv.Get(k), ev); err != nil {
				return err
			}
			m.SetMapIndex(reflect.ValueOf(k), ev)
		}
		rv.Set(m)
		return nil

	case reflect.Struct:
		return readStructFields(jv, rv)

	case reflect.Interface:
		if rv.NumMethod() == 0 {
			switch jv.Type() {
			case js.TypeBoolean:
				rv.Set(reflect.ValueOf(jv.Bool()))
			case js.TypeNumber:
				rv.Set(reflect.ValueOf(jv.Float()))
			case js.TypeString:
				rv.Set(reflect.ValueOf(jv.String()))
			}
		}
		return nil

	default:
		return fmt.Errorf("wire: unsupported unmarshal kind %s", rv.Kind())
	}
}

func readStructFields(jv js.Value, rv reflect.Value) error {
	rt := rv.Type()
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() && !sf.Anonymous {
			continue
		}
		fv := rv.Field(i)
		if sf.Anonymous && sf.Tag.Get("json") == "" {
			embedded := fv
			if embedded.Kind() == reflect.Pointer {
				if embedded.IsNil() {
					embedded.Set(reflect.New(embedded.Type().Elem()))
				}
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				if err := readStructFields(jv, embedded); err != nil {
					return err
				}
				continue
			}
		}
		if !sf.IsExported() {
			continue
		}
		name, _, skip := parseJSONTag(sf)
		if skip {
			continue
		}
		val := jv.Get(name)
		if val.IsUndefined() && name != sf.Name {
			val = jv.Get(sf.Name)
		}
		if val.IsUndefined() || val.IsNull() {
			continue
		}
		if err := fromJS(val, fv); err != nil {
			return err
		}
	}
	return nil
}

func parseJSONTag(sf reflect.StructField) (name string, omitEmpty bool, skip bool) {
	tag := sf.Tag.Get("json")
	if tag == "-" {
		return "", false, true
	}
	if tag == "" {
		return sf.Name, false, false
	}
	parts := strings.Split(tag, ",")
	name = parts[0]
	if name == "" {
		name = sf.Name
	}
	for _, opt := range parts[1:] {
		if opt == "omitempty" {
			omitEmpty = true
		}
	}
	return name, omitEmpty, false
}
