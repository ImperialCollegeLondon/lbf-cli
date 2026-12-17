// Package profiles holds the profiles compiled into lbf, and the schema every profile must meet.
package profiles

import _ "embed"

//go:embed bronze/0.9.0/profile.json
var Bronze []byte

// Earlier bronze versions that lay the crate's root out as Bronze does, so profiles built on them still work.
var EarlierBronze = [][]byte{bronze080}

//go:embed bronze/0.8.0/profile.json
var bronze080 []byte

//go:embed profile.schema.json
var Schema []byte
