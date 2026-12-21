package mongochaos

import (
	"testing"

	"github.com/CemAkan/pastaay/pkg/config"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestRunCommandPreservesError(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{Version: 1, Policies: []config.Policy{{Type: "mongo", Target: "runCommand", ErrorChance: 1, ErrorBody: "injected"}}})
	d := &Database{mgr: mgr}
	if err := d.RunCommand(t.Context(), bson.D{{Key: "ping", Value: 1}}).Err(); err == nil || err.Error() != "injected" {
		t.Fatalf("got %v", err)
	}
}
