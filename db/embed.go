// Package db ฝัง migration ไว้ใน binary
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
