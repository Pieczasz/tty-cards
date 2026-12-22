package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type view int

const (
	viewUnknown view = iota
	viewHome
	viewCreate
	viewJoin
	viewLobby
	viewLobbyLeave
	viewGame
	viewForfeit
	viewGameOver
	viewFinale
	viewFinaleOver
)

const gameKeys = "←/→ pick"

// Home is matched last: its key bar is the least specific marker.
var viewMarkers = []struct {
	marker string
	view   view
}{
	{"back to lobby", viewGameOver},
	{"enter continue", viewFinaleOver},
	{"any key skip", viewFinale},
	{"Leave and forfeit this game?", viewForfeit},
	{"> YOUR TURN <", viewGame},
	{"Current turn:", viewGame},
	{gameKeys, viewGame},
	{"Leave the lobby?", viewLobbyLeave},
	{"Lobby Code:", viewLobby},
	{"[ Create Lobby ]", viewCreate},
	{"private lobby code", viewJoin},
	{"p profile", viewHome},
}

func classify(lines []string) view {
	text := strings.Join(lines, "\n")
	for _, candidate := range viewMarkers {
		if strings.Contains(text, candidate.marker) {
			return candidate.view
		}
	}
	return viewUnknown
}

type card struct {
	rank string
	suit string
}

const notFound = -1

type crazyTable struct {
	myTurn bool
	picker bool
	hand   []card
	cursor int
	top    string
	suit   string
}

var (
	stripCell   = regexp.MustCompile(`([ >])(10|[2-9AJQK])([♠♥♦♣])`)
	discardFace = regexp.MustCompile(`│(10|[2-9AJQK]) {7,8}│`)
	miniDiscard = regexp.MustCompile(`stock \d+ +\[ *(10|[2-9AJQK])[♠♥♦♣]\]`)
	suitLine    = regexp.MustCompile(`Current Suit: .+(Spades|Hearts|Diamonds|Clubs)`)
	lobbyCode   = regexp.MustCompile(`Lobby Code: ([A-Z0-9]{8})`)
	hiddenSeats = regexp.MustCompile(`\.\.\. and (\d+) more`)
	maxPlayers  = regexp.MustCompile(`Max Players: < (\d+) >`)
)

var suitGlyph = map[string]string{"Spades": "♠", "Hearts": "♥", "Diamonds": "♦", "Clubs": "♣"}

func parseCrazy(lines []string) crazyTable {
	t := crazyTable{cursor: notFound}
	pastTurnStatus := false
	var handLines []string
	for i, line := range lines {
		switch {
		case strings.Contains(line, "> YOUR TURN <"):
			t.myTurn, pastTurnStatus = true, true
		case strings.Contains(line, "Current turn:"):
			pastTurnStatus = true
		case strings.Contains(line, "Pick a suit:"):
			t.picker = true
		case suitLine.MatchString(line):
			t.suit, t.top = suitGlyph[suitLine.FindStringSubmatch(line)[1]], discardAbove(lines[:i])
		case pastTurnStatus && strings.Contains(line, gameKeys):
			return t.withHand(handLines)
		case pastTurnStatus:
			handLines = append(handLines, line)
		}
	}
	return t.withHand(handLines)
}

func (t crazyTable) withHand(lines []string) crazyTable {
	if fan := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "╭") }); fan != notFound {
		t.hand, t.cursor = fanCards(lines[fan:])
		return t
	}
	for _, line := range lines {
		t = t.withHandStripRow(line)
	}
	return t
}

const (
	fanFaceRows  = 7
	fanFaceWidth = 9
	suitGlyphs   = "♠♥♦♣"
)

func cells(line string) []rune {
	return []rune(strings.ReplaceAll(line, "\ufe0e", ""))
}

func fanCards(lines []string) (hand []card, cursor int) {
	cursor = notFound
	if len(lines) < fanFaceRows+3 {
		return nil, cursor
	}
	starts := cardStarts(cells(lines[0]))
	faces := make([][]rune, fanFaceRows)
	for r := range faces {
		faces[r] = cells(lines[1+r])
	}
	labels := cells(lines[fanFaceRows+2])
	for j, start := range starts {
		end := start + 1 + fanFaceWidth
		if j+1 < len(starts) {
			end = starts[j+1]
		}
		hand = append(hand, fanCard(faces, start+1, end))
		if markedBetween(labels, start, end) {
			cursor = j
		}
	}
	return hand, cursor
}

func cardStarts(border []rune) []int {
	var starts []int
	for i, r := range border {
		if r == '╭' {
			starts = append(starts, i)
		}
	}
	return starts
}

func region(row []rune, from, to int) string {
	return string(row[min(from, len(row)):min(to, len(row))])
}

func fanCard(faces [][]rune, from, to int) card {
	rank, _, _ := strings.Cut(strings.TrimSpace(strings.Trim(region(faces[0], from, to), "│ ")), " ")
	c := card{rank: rank}
	for _, row := range faces[1:] {
		if i := strings.IndexAny(region(row, from, to), suitGlyphs); i >= 0 {
			r, _ := utf8.DecodeRuneInString(region(row, from, to)[i:])
			c.suit = string(r)
			break
		}
	}
	return c
}

func markedBetween(labels []rune, from, to int) bool {
	return strings.ContainsAny(region(labels, from, to), ">^")
}

func (t crazyTable) withHandStripRow(line string) crazyTable {
	cards, cursor := stripCards(line)
	if cursor != notFound {
		t.cursor = len(t.hand) + cursor
	}
	t.hand = append(t.hand, cards...)
	return t
}

func stripCards(line string) (cards []card, cursor int) {
	cursor = notFound
	for _, m := range stripCell.FindAllStringSubmatch(line, -1) {
		if m[1] == ">" {
			cursor = len(cards)
		}
		cards = append(cards, card{rank: strings.TrimSpace(m[2]), suit: m[3]})
	}
	return cards, cursor
}

func discardAbove(lines []string) string {
	for _, line := range slices.Backward(lines) {
		if m := discardFace.FindStringSubmatch(line); m != nil {
			return m[1]
		}
		if m := miniDiscard.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

type move struct {
	keys string
	wild bool
}

var drawMove = move{keys: keyDraw}

const digitSelectableCards = 10

func (t crazyTable) choose() move {
	if t.isUnreadable() {
		return drawMove
	}
	firstEight := notFound
	for i, c := range t.hand {
		switch {
		case c.rank == "8":
			if firstEight == notFound {
				firstEight = i
			}
		case c.suit == t.suit || c.rank == t.top:
			return move{keys: t.selectKeys(i) + keyEnter}
		}
	}
	if firstEight != notFound {
		return move{keys: t.selectKeys(firstEight) + keyEnter, wild: true}
	}
	return drawMove
}

func (t crazyTable) isUnreadable() bool {
	return t.top == "" || t.suit == "" || len(t.hand) == 0
}

func (t crazyTable) selectKeys(i int) string {
	if i < digitSelectableCards {
		return strconv.Itoa(i)
	}
	from := max(t.cursor, 0)
	if i >= from {
		return strings.Repeat(keyRight, i-from)
	}
	return strings.Repeat(keyLeft, from-i)
}

const (
	keyUp    = "\x1b[A"
	keyDown  = "\x1b[B"
	keyRight = "\x1b[C"
	keyLeft  = "\x1b[D"
	keyEnter = "\r"
	keyEsc   = "\x1b"

	keyNewGame     = "n"
	keyJoinBrowser = "f"
	keyEnterCode   = "c"
	keyReady       = "r"
	keyDecline     = "n"
	keyDraw        = "d"
	keySkip        = " "
)

func parseLobbyCode(lines []string) string {
	for _, line := range lines {
		if m := lobbyCode.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

func guestCount(lines []string) int {
	n := 0
	for _, line := range lines {
		n += strings.Count(line, "[Guest]")
		if m := hiddenSeats.FindStringSubmatch(line); m != nil {
			hidden, _ := strconv.Atoi(m[1])
			n += hidden
		}
	}
	return n
}

const (
	rowGame = iota
	rowMaxPlayers
	rowVisibility
	rowMode
	rowSubmit
)

var createRows = []string{"Game:", "Max Players:", "Visibility:", "Mode:", "[ Create Lobby ]"}

func createKey(lines []string, seats int) string {
	cursor, firstUnsetRow := createFormProgress(lines, seats)
	switch {
	case cursor == notFound:
		return ""
	case cursor < firstUnsetRow:
		return keyDown
	case cursor > firstUnsetRow:
		return keyUp
	case firstUnsetRow == rowSubmit:
		return keyEnter
	case firstUnsetRow == rowMaxPlayers && playersOver(lines, seats):
		return keyLeft
	}
	return keyRight
}

func createFormProgress(lines []string, seats int) (cursor, firstUnsetRow int) {
	cursor, firstUnsetRow = notFound, rowSubmit
	for _, line := range lines {
		for row, label := range createRows {
			if !strings.Contains(line, label) {
				continue
			}
			if strings.Contains(line, "> "+label) {
				cursor = row
			}
			if row < firstUnsetRow && !createRowDone(row, line, seats) {
				firstUnsetRow = row
			}
		}
	}
	return cursor, firstUnsetRow
}

func createRowDone(row int, line string, seats int) bool {
	switch row {
	case rowGame:
		return strings.Contains(line, "< Crazy Eights >")
	case rowMaxPlayers:
		m := maxPlayers.FindStringSubmatch(line)
		return len(m) > 1 && m[1] == strconv.Itoa(seats)
	case rowVisibility:
		return strings.Contains(line, "Public")
	case rowMode:
		return strings.Contains(line, "Casual")
	}
	return true
}

func playersOver(lines []string, seats int) bool {
	for _, line := range lines {
		if m := maxPlayers.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n > seats
		}
	}
	return false
}
