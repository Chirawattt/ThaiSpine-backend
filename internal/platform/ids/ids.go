// Package ids: id ในฐานข้อมูลเป็น bigint แต่หน้าจอใช้ string
package ids

import (
	"encoding/json"
	"strconv"
)

type ID int64

func Parse(s string) (ID, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	return ID(n), err
}

func (i ID) String() string { return strconv.FormatInt(int64(i), 10) }

func (i ID) MarshalJSON() ([]byte, error) { return []byte(`"` + i.String() + `"`), nil }

func (i *ID) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == "" {
		*i = 0
		return nil
	}
	n, err := Parse(s)
	*i = n
	return err
}
