package game

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

type Look struct {
	ID          int
	Name, Sheet string
}

//go:embed appearances.json
var appearanceData []byte

var Looks = loadLooks()

func loadLooks() []Look {
	var out []Look
	if err := json.Unmarshal(appearanceData, &out); err != nil {
		panic(err)
	}
	for i := range out {
		if out[i].Sheet == "" {
			out[i].Sheet = fmt.Sprintf("look-%d.png", out[i].ID)
		}
	}
	return out
}

func FindLook(id int) (Look, bool) {
	for _, look := range Looks {
		if look.ID == id {
			return look, true
		}
	}
	return Look{}, false
}

func RiderLook(id int64, selected int) Look {
	if look, ok := FindLook(selected); ok {
		return look
	}
	look, _ := FindLook(1 + int(uint64(id)%6))
	return look
}
