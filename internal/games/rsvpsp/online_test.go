package rsvpsp

import (
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

func TestSparkSettingsReadModeAndMap(t *testing.T) {
	body := make([]byte, baseFixed)
	body = ddl.AppendString(body, "(2)Synthetic host")
	body = append(body, 1)
	for i := uint32(1); i <= 12; i++ {
		value := i
		switch i {
		case 7:
			value = 2 // Team Survival
		case 8:
			value = 5 // Import/Export
		}
		body = ddl.AppendU32(body, value)
	}
	body = append(body, 0)
	record := append(ddl.AppendU32(nil, uint32(len(body))), body...)
	mode, level, ok := sparkSettings(record)
	if !ok || named(sparkModes, mode, "mode ") != "Team Survival" || named(sparkMaps, level, "map ") != "Import/Export" {
		t.Fatalf("mode %d, map %d, %v", mode, level, ok)
	}
	if named(sparkMaps, 3, "map ") != "map 3" {
		t.Fatal("unnamed map")
	}
	if _, _, ok := sparkSettings(record[:len(record)-10]); ok {
		t.Fatal("truncated record accepted")
	}
}
