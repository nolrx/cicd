package store

import "database/sql"

// nullStr maps "" -> SQL NULL so empty optional text isn't stored as ''.
func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nullMillis maps 0 -> SQL NULL for optional timestamps.
func nullMillis(m Millis) any {
	if m == 0 {
		return nil
	}
	return int64(m)
}

// requireRows turns a zero-rows-affected result into ErrNotFound.
func requireRows(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// b2i converts a bool to the 0/1 SQLite stores.
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
