package app

import (
	"log/slog"
	"net/http"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// adminHandler serves the admin API (docs/admin-api.md) for the titles'
// features, named as in the stats document.
func adminHandler(token admin.Token, defs []game.Definition, log *slog.Logger) http.Handler {
	games := make([]admin.Game, 0, len(defs))
	for _, def := range defs {
		name, platform := titleLabel(def)
		games = append(games, admin.Game{Slug: def.Key, Name: name, Platform: platform, Features: def.Admin})
	}
	return admin.Handler(admin.Config{Service: statsService, Token: token, Games: games, Log: log})
}
