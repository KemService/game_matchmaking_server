// Package migrations nhúng các file SQL để migration runner của admin-api dùng.
// Go không cho phép //go:embed đi ra ngoài thư mục của package, nên file nhúng
// được đặt cạnh migrations/*.sql.
package migrations

import "embed"

// FS chứa migrations/*.sql.
//
//go:embed *.sql
var FS embed.FS
