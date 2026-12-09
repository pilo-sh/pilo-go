package pilo

import "encoding/json"

// Nullable is a request field that can be left out, set, or set to null, where the API tells
// the three apart (a null removes the value, an absent field leaves it as it is). A nil
// *Nullable leaves the field out; build the others with Value and Null.
type Nullable[T any] struct {
	Value T
	// IsNull sends null, whatever Value holds.
	IsNull bool
}

// Value sets a nullable request field.
func Value[T any](v T) *Nullable[T] {
	return &Nullable[T]{Value: v}
}

// Null sets a nullable request field to null.
func Null[T any]() *Nullable[T] {
	return &Nullable[T]{IsNull: true}
}

// MarshalJSON implements json.Marshaler.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if n.IsNull {
		return []byte("null"), nil
	}
	return json.Marshal(n.Value)
}
