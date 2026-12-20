// Package db ฝัง migration และชุดตัวอย่างไว้ใน binary
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS

//go:embed seed.sql
var Seed string
