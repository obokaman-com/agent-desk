package config

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"
	"slices"
	"strconv"
)

// Object is a JSON object with its order, which is the one of JavaScript: first the names that are numbers, and one that is twice where it first
// was, with its last value.
type Object []Member

// Member is a name of an object and its value: nil, a bool, a float64, a string, a []any or an Object.
type Member struct {
	Name  string
	Value any
}

// Get is the value of a name, and whether it is there: a null is.
func (o Object) Get(name string) (any, bool) {
	if i := o.index(name); i >= 0 {
		return o[i].Value, true
	}
	return nil, false
}

// Field is the value of a name if it is of that type, and none if it is not.
func Field[T any](o Object, name string) T {
	v, _ := o.Get(name)
	t, _ := v.(T)
	return t
}

func (o Object) index(name string) int {
	return slices.IndexFunc(o, func(m Member) bool { return m.Name == name })
}

func (o *Object) set(name string, value any) {
	if i := o.index(name); i >= 0 {
		(*o)[i].Value = value
	} else {
		*o = append(*o, Member{name, value})
	}
}

func (o *Object) drop(name string) {
	*o = slices.DeleteFunc(*o, func(m Member) bool { return m.Name == name })
}

// MarshalJSONTo writes it in its order.
func (o Object) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, m := range o {
		if err := enc.WriteToken(jsontext.String(m.Name)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, m.Value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// ReadObject reads a text as JavaScript does. What is not an object is nil, which has nothing.
func ReadObject(text []byte) (Object, error) {
	var v any
	if err := json.Unmarshal(text, &v, jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true), json.WithUnmarshalers(json.UnmarshalFromFunc(value))); err != nil {
		return nil, err // with more after an object, it was read
	}
	o, _ := v.(Object)
	return o, nil
}

func value(dec *jsontext.Decoder, v *any) error {
	switch dec.PeekKind() {
	case jsontext.KindNumber:
		n, err := dec.ReadToken()
		if err != nil {
			return err
		}
		if f, err := n.Float(); err == nil { // one that is too big is written as null
			*v = f + 0 // and there is no -0
		}
		return nil
	case jsontext.KindBeginObject:
		o, at := Object{}, map[string]int{} // where each name is: a line of a transcript may have thousands
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		for dec.PeekKind() != jsontext.KindEndObject {
			var name string
			var x any
			if err := json.UnmarshalDecode(dec, &name); err != nil {
				return err
			}
			if err := json.UnmarshalDecode(dec, &x); err != nil {
				return err
			}
			if i, twice := at[name]; twice {
				o[i].Value = x
			} else {
				at[name] = len(o)
				o = append(o, Member{name, x})
			}
		}
		slices.SortStableFunc(o, func(a, b Member) int { return cmp.Compare(place(a.Name), place(b.Name)) })
		*v = o
		_, err := dec.ReadToken()
		return err
	default:
		return errors.ErrUnsupported
	}
}

// Where JavaScript puts a name: by its number if it is one of a list, and the others after them.
func place(name string) uint32 {
	if n, err := strconv.ParseUint(name, 10, 32); err == nil && strconv.FormatUint(n, 10) == name {
		return uint32(n)
	}
	return math.MaxUint32
}
