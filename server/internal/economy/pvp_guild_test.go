package economy

import (
	"strings"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// On n'attaque pas un membre de sa guilde, même en admin. Un ami, si.
func TestPvpTargetBlockSameGuild(t *testing.T) {
	g := uuid.New()
	other := uuid.New()
	old := time.Now().Add(-30 * 24 * time.Hour)
	target := &domain.Island{Player: domain.Player{ID: uuid.New(), GuildID: &g, CreatedAt: old, BeginnerProtectionForfeited: true}}
	attacker := &domain.Player{ID: uuid.New(), GuildID: &g, IsAdmin: true}
	if r := PvpTargetBlockReason(attacker, target, time.Now()); !strings.Contains(r, "guilde") {
		t.Fatalf("même guilde attaquable : %q", r)
	}
	attacker.GuildID = &other
	attacker.IsAdmin = false
	if r := PvpTargetBlockReason(attacker, target, time.Now()); r != "" {
		t.Fatalf("autre guilde bloquée : %q", r)
	}
	attacker.GuildID = nil
	if r := PvpTargetBlockReason(attacker, target, time.Now()); r != "" {
		t.Fatalf("sans guilde bloqué : %q", r)
	}
}
