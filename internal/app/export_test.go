package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/update"
)

// UpdateFound is what the background check sends when rel is out.
func UpdateFound(rel update.Release) tea.Msg { return updateFoundMsg{rel} }

// UpdateInstalled is what installing tag sends when it worked.
func UpdateInstalled(tag string) tea.Msg { return updateDoneMsg{tag: tag} }
