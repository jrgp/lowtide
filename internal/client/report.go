package client

import (
	"encoding/json"
	"image"

	"lowtide/internal/game"
)

// LayoutReport is where the client draws its main controls for a CSS viewport, in UI
// pixels, so browser tests can tap them in any orientation. The overworld controls are
// those with the D-pad shown; "compact" has them with it hidden.
func LayoutReport(cssW, cssH int) map[string]any {
	title, body, small := titleSpec.metrics(), bodySpec.metrics(), smallSpec.metrics()
	f := fontSet{&title, &body, &small}
	w, h := uiSize(cssW, cssH)
	l := screenLayout(w, h, f, false)
	pad := overworldControls(l, f)
	compact := screenLayout(w, h, f, true)
	bar := overworldControls(compact, f)
	labels := battleTabLabels(false, false)
	picker := switchGeometry(l, labels, f)
	foeEmblem, _, _, _ := cardHeader(battleCards(l.scene.Size())[1], "", "", f)
	var cards, bars [game.PartyMax]image.Rectangle
	for i, k := range picker.cards {
		cards[i], bars[i] = k.card, k.bar
	}
	tabs := map[string]image.Rectangle{}
	for i, r := range battleControls(l.controls, 2, 2, labels, f).tabs {
		tabs[labels[i]] = r
	}
	_, streakClose, _ := streakGeometry(l)
	header := headerGeometry(l, &small, 1)
	streak := header.streak
	chart := atlasChart(l)
	_, atlasTravel := atlasInfoGeometry(l.menu.Inset(6), chart, l.wide, true)
	// The Local map's Legend button, where no Fast Travel button moves it.
	atlasInfo, _ := atlasInfoGeometry(l.menu.Inset(6), chart, l.wide, false)
	atlasLegend := atlasTools(l.menu.Inset(6), atlasInfo, l.wide, false)[3]
	menu := l.menu.Inset(7)
	menuY := menu.Min.Y + 29
	var onlineRows, riderTravel [2]image.Rectangle
	for i := range onlineRows {
		onlineRows[i], riderTravel[i] = onlineRiderGeometry(menu, menuY+31, i, l.wide)
	}
	_, profileSide := riderColumns(menu, menuY, profileHeader+profileStats, l.wide)
	_, riderSide := riderColumns(menu, menuY, riderHeader, l.wide)
	riderMenu := map[string]image.Rectangle{}
	for i, r := range riderActions(riderSide) {
		riderMenu[riderActionLabels[i]] = r
	}
	trade := tradeGeometry(l, f)
	shop := itemListGeometry(l, "shop", true, f)
	var buys, bagIcons, bagUse [len(game.Items)]image.Rectangle
	for i, row := range shop.rows {
		buys[i] = row.buy
	}
	for i, row := range itemListGeometry(l, "bag", true, f).rows {
		bagIcons[i], bagUse[i] = row.icon, row.use
	}
	main := mainMenuLayout(menu, menuY, l.wide, f)
	mainMenu, settings := map[string]image.Rectangle{}, map[string]image.Rectangle{}
	for i, r := range main.buttons {
		mainMenu[mainMenuLabels[i]] = r
	}
	for i, r := range settingsLayout(menu, menuY, l.wide) {
		settings[settingsLabels[i]] = r
	}
	notice := 2 * body.line()
	if l.wide {
		notice = body.line()
	}
	account := accountLayout(menu, menuY, notice, l.wide, f)
	// A trainer's prompt answers sit at the bottom whatever the trainer says.
	answers := func(l layout) map[string]image.Rectangle {
		challenge := promptGeometry(l, line{speaker: "Trainer", text: "Battle?", facts: "Team: 1 monster, level 2",
			responses: []response{{label: "Not Now"}, {label: "Challenge", op: game.ActBattle}}}, f)
		ok := promptGeometry(l, line{speaker: "Trainer", text: "Later.", responses: []response{{label: "OK"}}}, f)
		return map[string]image.Rectangle{"Not Now": challenge.buttons[0], "Challenge": challenge.buttons[1], "OK": ok.buttons[0]}
	}
	accept, decline := inviteButtons(l)
	journey := journeyGeometry(l, f)
	return map[string]any{
		"size": image.Pt(w, h), "wide": l.wide, "controls": l.controls, "menu": l.menu,
		"arrows": pad.arrows, "padTargets": pad.targets, "interact": pad.interact, "emote": pad.emote, "party": pad.party, "bag": pad.bag, "menuButton": pad.menu, "toggle": pad.toggle,
		"scene": l.scene,
		// The presets that Emote opens, in game.Emotes order.
		"emoteMenu": emoteMenuGeometry(l, pad.emote, f).rows,
		// The overworld's view, which in portrait reaches under the dialogue box.
		"view": l.view, "dialogue": l.dialogue,
		// Battle cards' type emblems, the player's then the opponent's.
		"battleEmblems": [2]image.Rectangle{battleEmblem(l.scene, 0, f), battleEmblem(l.scene, 1, f)},
		// The check on the opponent's emblem for a species the rider has caught before.
		"caughtBadge": caughtBadge(foeEmblem).Add(l.scene.Min),
		// The overworld with the D-pad hidden, as desktops start.
		"compact": map[string]any{
			"scene": compact.scene, "view": compact.view, "dialogue": compact.dialogue, "controls": compact.controls,
			"interact": bar.interact, "emote": bar.emote, "party": bar.party, "bag": bar.bag, "menuButton": bar.menu, "toggle": bar.toggle,
			"emoteMenu": emoteMenuGeometry(compact, bar.emote, f).rows,
			"prompt":    answers(compact),
			"continue":  continueButton(compact, f),
		},
		// The Continue button that reads on from a battle message or skips a transition.
		"continue": continueButton(l, f),
		// A trainer's challenge prompt: Challenge (or Rematch) and Not Now, or OK when unavailable.
		"prompt": answers(l),
		// A duel or trade invite's Accept (or Cancel) and Decline.
		"invite": [2]image.Rectangle{accept, decline},
		"moves":  battleControls(l.controls, 2, 2, labels, f).cells,
		// The wild battle Bag's cells: its items in order, then Item info.
		"bagCells": bagCells(l.controls, labels, true, f),
		// The monster selection's cards in party order, and their HP bars with the HP label.
		"switch": cards, "switchBars": bars,
		"tabs":   tabs,
		"streak": streak, "streakClose": streakClose,
		"shopBuy": buys,
		// The first-partner picker's starter buttons in game.Dex order, and its Type advantage panel.
		"starters": starterGeometry(l.menu, f).buttons, "typeAdvice": starterGeometry(l.menu, f).advice,
		// The journey screen that follows: Start exploring and its cards' icon wells, in order.
		"startExploring": journey.start, "journeyWells": [3]image.Rectangle{journey.cards[0].well, journey.cards[1].well, journey.cards[2].well},
		// The overworld Bag's item icons, in item order.
		"bagIcons": bagIcons,
		// The overworld Bag's Use buttons, in item order, empty for items not used on monsters.
		"bagUse":    bagUse,
		"atlasView": chart.Inset(7), "atlasTravel": atlasTravel, "atlasLegend": atlasLegend, "profileTravel": profileTravel(profileSide),
		"onlineRows": onlineRows, "riderTravel": riderTravel, "onlineTop": header.online.Min.Add(header.online.Size().Div(2)), "settings": header.settings, "mapButton": header.atlas, "sound": header.sound,
		// The top bar's name button for "Rider 1", which opens the rider's own profile (none in portrait).
		"headerName": headerName(header, small.width("Rider 1")),
		"directions": []string{"down", "left", "right", "up"},
		// The main menu's buttons and Progress panel with its tab, settings and guide, with
		// the Back button they share.
		"mainMenu": mainMenu, "progress": main.panel, "progressTab": main.tab, "settingsRows": settings, "guideHelp": guideHelp(menu, f), "back": backButton(menu),
		"accountCredits": account.credits, "accountDiagnostics": account.diagnostics, "accountAction": account.logout,
		// Party and Storage: a full Party of six, and Storage holding 65, which pages. A trade's
		// monster pick shows a full Party with only the offer button.
		"roster": map[string]any{"party": rosterReport(l, game.PartyMax, true, f), "storage": rosterReport(l, 65, false, f),
			"trade": rosterReport(l, game.PartyMax, false, f)},
		// The battle and overworld Bag's item picker: Party's cards in party order, their HP bars and Back.
		"tonic": tonicReport(l, f),
		// A nearby rider's buttons, by label, and a trade's review screen.
		"riderMenu": riderMenu,
		"trade": map[string]any{"cancel": trade.cancel, "offer": trade.offer, "confirm": trade.confirm,
			"give": trade.cards[0].card, "receive": trade.cards[1].card},
	}
}

func tonicReport(l layout, f fontSet) map[string]any {
	g := tonicGeometry(l, game.Items[2], f)
	var cards, bars [game.PartyMax]image.Rectangle
	for i, k := range g.cards {
		cards[i], bars[i] = k.card, k.bar
	}
	return map[string]any{"cards": cards, "bars": bars, "back": g.back}
}

// rosterReport is Party or Storage's geometry for n monsters: its tabs, the cards on a
// page, the page controls (empty when one page holds them all) and the action row.
func rosterReport(l layout, n int, party bool, f fontSet) map[string]any {
	g := rosterGeometry(l, n, party, f)
	cards := make([]image.Rectangle, len(g.cards))
	for i, k := range g.cards {
		cards[i] = k.card
	}
	return map[string]any{
		"tabs": g.tabs, "back": g.back, "cards": cards, "perPage": g.perPage(), "columns": g.columns, "rows": g.rows,
		"prev": g.prev, "next": g.next, "position": g.position, "summary": g.summary,
		"actions": partyActionButtons(g.actions, f), "add": g.actions,
	}
}

// soundReport is the sound as window.lowtideSound() reports it: the recent cues asked for,
// the volume step and mute, whether a gesture has unlocked audio, and web/sound.js's own
// report of the cues it played, how many are sounding and how soon each started.
type soundReport struct {
	soundLog
	Volume          int
	Muted, Unlocked bool
	Audio           json.RawMessage
}
