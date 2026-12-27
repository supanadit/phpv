package args

import (
	"encoding/json"
	"os"
)

// printJSON marshals v to stdout as indented JSON. All JSON responses include
// a schema_version field for forward compatibility.
func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// jsonResponse wraps a payload with a schema version.
type jsonResponse struct {
	SchemaVersion int `json:"schema_version"`
	Data          any `json:"data"`
}
