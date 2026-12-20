package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"thaispine/db"
	"thaispine/internal/platform"
)

// SeedSample ใส่ชุดตัวอย่างลงร้านที่ยังไม่มีห้องและบริการ (ร้านต้องมีแล้วจาก create-owner)
func SeedSample(ctx context.Context, a *platform.App) error {
	return pgx.BeginFunc(ctx, a.Pool, func(tx pgx.Tx) error {
		q := a.Q.WithTx(tx)
		id, err := q.FirstStore(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("ยังไม่มีร้าน สั่ง create-owner ก่อน")
		}
		if err != nil {
			return err
		}
		used, err := q.HasMasterData(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return errors.New("มีห้องหรือบริการอยู่แล้ว ไม่ใส่ชุดตัวอย่างทับ")
		}
		_, err = tx.Exec(ctx, db.Seed)
		return err
	})
}
