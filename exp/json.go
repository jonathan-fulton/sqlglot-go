package exp

import (
	"bytes"
	"encoding/json"
)

// unmarshalUseNumber unmarshals JSON keeping numbers as json.Number, so
// integer/float formatting survives a load/dump round trip.
func unmarshalUseNumber(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}
