package work

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
)

//go:embed skill/SKILL.md
var skill []byte

// PlaceSkill writes the skill where the AIs on this computer look by themselves, and answers where. The skill names the place of the
// program: nobody has to change the PATH, and an app that was open before finds it too.
func PlaceSkill(home, program string) ([]string, error) {
	var places []string
	text := bytes.ReplaceAll(skill, []byte("{program}"), []byte(filepath.ToSlash(program)))
	for _, one := range []struct{ sign, skills string }{{".claude", ".claude/skills"}, {".codex", ".agents/skills"}, {".agents", ".agents/skills"}} {
		if _, err := os.Stat(filepath.Join(home, one.sign)); err != nil {
			continue
		}
		dir := filepath.Join(home, filepath.FromSlash(one.skills), "shardpilot-work")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return places, err
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), text, 0o600); err != nil {
			return places, err
		}
		if len(places) == 0 || places[len(places)-1] != dir {
			places = append(places, dir)
		}
	}
	return places, nil
}
