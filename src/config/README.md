# config

`Load` reads the TOML subset used by the product: sections with optional
trailing `#` comments, scalar `key = value` lines, quoted strings, inline `#`
comments, and blank lines. Other syntax fails with a line number.
`StrictString`, `StrictInt`, and `StrictFloat` fail with the section, key, and
value when a required value is missing or malformed. `String`, `Int`, `Float`,
`Bool`, and `Has` read values from the parsed `File`.

This subset is deliberately narrow. Arrays, tables, and multiline strings are
not part of the project configuration format.
