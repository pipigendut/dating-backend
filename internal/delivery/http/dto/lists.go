package base

import (
	"encoding/json"
	"reflect"
)

var rawMessageType = reflect.TypeOf(json.RawMessage{})

// withEmptyLists returns data with every nil slice in it, at any depth, made
// an empty one, so the API sends [] and never null for a list. Raw JSON and
// byte slices are left alone ([]byte is base64, json.RawMessage must stay
// valid JSON).
func withEmptyLists(data any) any {
	if data == nil {
		return nil
	}
	v := reflect.ValueOf(data)
	// Work on an addressable copy, so struct fields can be set.
	cp := reflect.New(v.Type()).Elem()
	cp.Set(v)
	fillLists(cp, 0)
	return cp.Interface()
}

// maxDepth guards against a value that refers back to itself.
const maxDepth = 32

func fillLists(v reflect.Value, depth int) {
	if depth > maxDepth {
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		e := v.Elem()
		if v.Kind() == reflect.Interface && !e.CanSet() {
			// A value inside an interface cannot be set in place: copy it.
			cp := reflect.New(e.Type()).Elem()
			cp.Set(e)
			fillLists(cp, depth+1)
			if v.CanSet() {
				v.Set(cp)
			}
			return
		}
		fillLists(e, depth+1)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if f := v.Field(i); f.CanSet() {
				fillLists(f, depth+1)
			}
		}
	case reflect.Slice:
		if v.Type() == rawMessageType || v.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		if v.IsNil() {
			if v.CanSet() {
				v.Set(reflect.MakeSlice(v.Type(), 0, 0))
			}
			return
		}
		for i := 0; i < v.Len(); i++ {
			fillLists(v.Index(i), depth+1)
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			fillLists(v.Index(i), depth+1)
		}
	case reflect.Map:
		// Map values cannot be set in place: fill a copy and put it back.
		for _, k := range v.MapKeys() {
			cp := reflect.New(v.Type().Elem()).Elem()
			cp.Set(v.MapIndex(k))
			fillLists(cp, depth+1)
			v.SetMapIndex(k, cp)
		}
	}
}
