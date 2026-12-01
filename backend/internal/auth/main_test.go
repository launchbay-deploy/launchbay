package auth

import (
	"os"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// productionBcryptCost is BcryptCost as the package initialises it, captured
// before TestMain lowers it.
var productionBcryptCost = BcryptCost

// The tests exercise hashing, not the cost of it, so they hash at bcrypt's
// minimum cost. At the production cost the package took over half a minute.
func TestMain(m *testing.M) {
	BcryptCost = bcrypt.MinCost
	os.Exit(m.Run())
}

func TestBcryptCost_ProductionDefault(t *testing.T) {
	if productionBcryptCost != 12 {
		t.Errorf("production BcryptCost = %d, want 12", productionBcryptCost)
	}
}
