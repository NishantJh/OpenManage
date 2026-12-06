package main

import (
	"encoding/json"
	"reflect"
)

// normalizeJSON returns a copy of v with nil slices and maps replaced by empty ones, so a
// JSON list field is always [] and a JSON object field is always {}. The web calls .length
// on list fields; a nil slice encodes as null and crashes the page.
//
// []byte is left alone: it is binary data (base64 in JSON), not a list. Types with their own
// JSON encoding (time.Time, json.RawMessage, ...) are left alone too.
func normalizeJSON(v any) any {
	if v == nil {
		return nil
	}
	return normalizeJSONValue(reflect.ValueOf(v)).Interface()
}

var jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

func normalizeJSONValue(v reflect.Value) reflect.Value {
	if !v.IsValid() {
		return v
	}
	t := v.Type()
	if t.Implements(jsonMarshalerType) || reflect.PointerTo(t).Implements(jsonMarshalerType) {
		return v
	}
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(t).Elem()
		out.Set(normalizeJSONValue(v.Elem()))
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out := reflect.New(t.Elem())
		out.Elem().Set(normalizeJSONValue(v.Elem()))
		return out
	case reflect.Struct:
		out := reflect.New(t).Elem()
		out.Set(v)
		for i := 0; i < v.NumField(); i++ {
			if out.Field(i).CanSet() {
				out.Field(i).Set(normalizeJSONValue(v.Field(i)))
			}
		}
		return out
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return v
		}
		if v.IsNil() {
			return reflect.MakeSlice(t, 0, 0)
		}
		out := reflect.MakeSlice(t, v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(normalizeJSONValue(v.Index(i)))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return reflect.MakeMap(t)
		}
		out := reflect.MakeMapWithSize(t, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), normalizeJSONValue(iter.Value()))
		}
		return out
	case reflect.Array:
		out := reflect.New(t).Elem()
		out.Set(v)
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(normalizeJSONValue(v.Index(i)))
		}
		return out
	default:
		return v
	}
}
