package setup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/pictures"
	"audit/internal/validation"
)

// MaxLogoSize is the largest file of a logo: 150 KB, however a computer counts them.
const MaxLogoSize = 150 * 1024

// ErrMismatch means that not every byte of a file arrived.
var ErrMismatch = errors.New("the file did not arrive whole")

// SaveBranding changes the name, the logo and the colour of the company. Finished reports keep what they had.
func (s *Service) SaveBranding(ctx context.Context, who access.Person, b model.Branding) (model.Branding, error) {
	b.Name = oneLine(b.Name)
	return b, access.Tx(ctx, s.db, who, forAll, func(tx *sql.Tx, who access.Person) error {
		r := &audits.Refusal{}
		checkName(r, "name", b.Name)
		if err := checkLogo(ctx, tx, r, who.CompanyID, "logoId", b.LogoID); err != nil {
			return err
		}
		if problem := validation.ColourProblem(b.BrandColour); problem != "" {
			r.Add("brandColour", problem)
		}
		if err := result(r); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE companies SET name = ?, logo_id = nullif(?, ''), brand_colour = ?, updated_at = ? WHERE id = ?`,
			b.Name, b.LogoID, b.BrandColour, db.Time(s.now()), who.CompanyID)
		return err
	})
}

func checkLogo(ctx context.Context, tx *sql.Tx, r *audits.Refusal, companyID, field, id string) error {
	if id == "" {
		return nil
	}
	ours, err := has(ctx, tx, `SELECT 1 FROM logos WHERE id = ? AND company_id = ?`, id, companyID)
	if !ours {
		r.Add(field, "Choose the logo again.")
	}
	return err
}

// Whole says whether these are the bytes that the SHA-256 was made of.
func Whole(data []byte, sum string) bool {
	got := sha256.Sum256(data)
	return hex.EncodeToString(got[:]) == sum
}

// SaveLogo keeps the picture of a logo under an id that the browser made. An id that has one already keeps it.
func (s *Service) SaveLogo(ctx context.Context, who access.Person, id, sum string, data []byte) (model.Logo, error) {
	out := model.Logo{ID: id}
	if len(data) > MaxLogoSize {
		return out, refuse("logoId", "This file is too large. Choose one of up to 150 KB.")
	}
	if !Whole(data, sum) {
		return out, ErrMismatch
	}
	kind, logo, err := pictures.Logo(data)
	switch {
	case errors.Is(err, pictures.ErrTooLarge):
		return out, refuse("logoId", fmt.Sprintf("This picture is too large. Choose one of up to %d pixels on each side.", pictures.LogoSide))
	case errors.Is(err, pictures.ErrUnreadable):
		return out, refuse("logoId", "This is not a PNG or JPG that can be opened. Choose another file.")
	case err != nil:
		return out, err
	}
	return out, access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		isNew, err := free(ctx, tx, who.CompanyID, "logos", id)
		if err != nil || !isNew {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO logos (id, company_id, type, content, created_at) VALUES (?, ?, ?, ?, ?)`, id, who.CompanyID, kind, logo, db.Time(s.now()))
		return err
	})
}
