package move

// Row is a row of a bundle file, its fields still in the text of the bulk copy format. A part reads the rows of
// its own files through it, by the positions it checked with Part.Columns.
type Row [][]byte

// Value is a field of a row, decoded: Text is nil and Null true for a NULL.
type Value struct {
	Text []byte
	Null bool
}

// ReadRows returns the rows of a file of the bundle at dir, by its path (TenantTablePath, OrganizationTablePath).
func ReadRows(dir, path string) ([]Row, error) {
	text, err := readFile(dir, File{Table: path, File: path})
	if err != nil {
		return nil, err
	}
	lines, err := rows(text)
	if err != nil {
		return nil, err
	}
	out := make([]Row, len(lines))
	for i, l := range lines {
		out[i] = splitRow(l)
	}
	return out, nil
}

// Len is the number of fields.
func (r Row) Len() int { return len(r) }

// Field decodes the field at a position.
func (r Row) Field(i int) (Value, error) {
	v, null, err := decodeField(r[i])
	if err != nil {
		return Value{}, err
	}
	return Value{Text: v, Null: null}, nil
}

// Bytea decodes the text of a bytea column into the bytes it holds.
func (v Value) Bytea() ([]byte, error) { return byteaOf(v.Text) }
