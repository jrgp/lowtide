package storage

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

// wildcard matches star projections after SELECT, SELECT DISTINCT or RETURNING, bare or
// table-qualified, across line breaks, but not aggregates such as COUNT(*).
var wildcard = regexp.MustCompile(`(?is)\b(SELECT(\s+DISTINCT)?|RETURNING)\s+(\w+\.)?\*|,\s*\w+\.\*`)

// TestNoWildcardProjections keeps queries naming their columns, so a new column can't
// change what an existing query returns or break the struct sqlx scans it into.
func TestNoWildcardProjections(t *testing.T) {
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	checked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "build", "dist", "node_modules", "art", "assets", "data":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".py", ".sql", ".sh":
		default:
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		src := string(raw)
		for _, at := range wildcard.FindAllStringIndex(src, -1) {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s:%d: wildcard projection %q; list the columns", rel, strings.Count(src[:at[0]], "\n")+1, src[at[0]:at[1]])
		}
		return nil
	})
	require.NoError(t, err)
	assert.Greater(t, checked, 20, "the scan found the source files")
}

// TestNewColumnsDontBreakQueries adds an unrelated column to every table, as a future
// migration might, and checks every read still scans into its struct.
func TestNewColumnsDontBreakQueries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	a := login(t, db, Identity{ID: "1", Name: "ana", DisplayName: "Ana"})
	b := login(t, db, Identity{ID: "2", Name: "ben", DisplayName: "Ben"})
	pa, err := db.Load(a)
	require.NoError(t, err)
	_, err = pa.Act(game.ActStarter, 0, 0, time.Now())
	require.NoError(t, err)
	pa.Bag[1], pa.Badges[0], pa.ReadyAt[1][0] = 2, true, time.Now().Unix()
	pa.Storage = append(pa.Storage, pa.Party[0])
	pa.Storage[0].ID, pa.NextID = pa.NextID, pa.NextID+1
	pa.Party[0].Pending = 1 << 5
	pa.Battle = &game.Battle{Title: "Wild Pogo", Wild: true, Trainer: -1, Log: []string{"Wild Pogo appeared!"},
		Foes: []game.Monster{wildFoe(9, 3)}, Hitters: []int{pa.Party[0].ID}}
	require.NoError(t, db.Save(pa))
	pb, err := db.Load(b)
	require.NoError(t, err)
	team := []game.TeamMember{{Species: 2, Level: 5}}
	_, err = db.SaveDuel(Duel{Key: "m1", Started: time.Now(), Finished: time.Now(), Turns: 3, Reason: game.EndKnockout,
		Sides: [2]game.DuelSide{{Player: a, Result: game.DuelWon, Team: team}, {Player: b, Result: game.DuelLost, Team: team}}}, pa, pb)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	raw, err := Open(path)
	require.NoError(t, err)
	var tables []string
	require.NoError(t, raw.sql.Select(&tables, "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'"))
	require.NotEmpty(t, tables)
	for _, table := range tables {
		_, err := raw.sql.Exec(`ALTER TABLE "` + table + `" ADD COLUMN zz_future INTEGER`)
		require.NoError(t, err, table)
	}
	require.NoError(t, raw.Close())

	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	got, err := db.Load(a)
	require.NoError(t, err)
	assert.Equal(t, pa, got)
	got.Money++
	require.NoError(t, db.Save(got))
	require.NoError(t, db.SavePositions([]game.Player{got}))
	_, err = db.Players()
	require.NoError(t, err)
	_, err = db.Session([]byte("missing"), time.Now())
	assert.Error(t, err)
	_, err = db.Record(a, b)
	require.NoError(t, err)
	_, _, err = db.Rivals(a, 0, 0, 10)
	require.NoError(t, err)
	_, err = db.Rival(a, b)
	require.NoError(t, err)
	history, _, err := db.History(a, 0, nil, 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	_, err = db.DuelDetail(a, history[0].ID)
	require.NoError(t, err)
}

func wildFoe(species, level int) game.Monster {
	m := game.Monster{Species: species, Level: level}
	for i, id := range m.Moves() {
		m.Learned[i] = id + 1
	}
	m.Heal()
	return m
}
