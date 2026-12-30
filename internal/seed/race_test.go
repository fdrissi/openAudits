//go:build race

package seed_test

import "audit/internal/seed"

func init() { bulk = seed.Size{Sites: 500, Audits: 200, OldChecklists: 16, Schedules: 40} }
