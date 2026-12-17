// Package profiles holds the profile compiled into lbf, and the schema every schema of a file's contents must meet.
package profiles

import _ "embed"

//go:embed bronze/0.10.1/ro-crate-metadata.json
var Bronze []byte

//go:embed contents.schema.json
var ContentsSchema []byte
