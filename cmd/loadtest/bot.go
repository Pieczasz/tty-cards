package main

import (
	"errors"
	"io"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
)

type pace struct {
	thinkMin, thinkMax time.Duration
	menu               time.Duration
}

//nolint:gosec // G404: think-time jitter, not a secret
func jitter(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + rand.N(hi-lo)
}

func (p pace) think() time.Duration { return jitter(p.thinkMin, p.thinkMax) }
func (p pace) key() time.Duration   { return jitter(p.menu/2, p.menu*3/2) }

type table struct {
	once  sync.Once
	ready chan struct{}
	code  string
}

func newTable() *table { return &table{ready: make(chan struct{})} }

func (t *table) publish(code string) {
	t.once.Do(func() {
		t.code = code
		close(t.ready)
	})
}

type botStats interface {
	moved(rtt time.Duration)
	notApplied()
	gameOver()
	fail(err error)
}

const (
	settleTimeout = 5 * time.Second
	joinTimeout   = 15 * time.Second
	lobbyPatience = 60 * time.Second
)

var errParked = errors.New("bot parked")

type bot struct {
	host  bool
	seats int
	table *table
	scr   *screen
	keys  io.Writer
	pace  pace
	stats botStats
	stop  <-chan struct{}

	seated         bool
	readied        bool
	lobbySince     time.Time
	codeTypedAt    time.Time
	leftGameOverAt time.Time
	pending        *pendingMove
	forceDraw      bool

	keysSentAtVersion uint64
	keysSentAt        time.Time
}

type pendingMove struct {
	at               time.Time
	hand             int
	awaitsSuitPicker bool
}

func (b *bot) run() {
	for {
		lines, version, changed := b.scr.snapshot()
		wait, err := time.Second, error(nil)
		if b.serverHasReadLastKeys(version) {
			wait, err = b.step(lines)
		}
		if err != nil {
			b.park(err)
			return
		}
		select {
		case <-b.stop:
			return
		case <-changed:
		case <-time.After(wait):
		}
	}
}

func (b *bot) serverHasReadLastKeys(screenVersion uint64) bool {
	return screenVersion > b.keysSentAtVersion || time.Since(b.keysSentAt) > settleTimeout
}

func (b *bot) park(err error) {
	if !errors.Is(err, errParked) {
		b.stats.fail(err)
	}
	<-b.stop
}

func (b *bot) step(lines []string) (time.Duration, error) {
	switch classify(lines) {
	case viewHome:
		return b.home()
	case viewCreate:
		return time.Second, b.press(createKey(lines, b.seats))
	case viewJoin:
		return b.join(lines)
	case viewLobby:
		return b.lobby(lines)
	case viewLobbyLeave, viewForfeit:
		return time.Second, b.press(keyDecline)
	case viewGame:
		return b.game(lines)
	case viewGameOver:
		return b.gameOverScreen()
	case viewFinale:
		b.settleWinningMove()
		return time.Second, b.press(keySkip)
	case viewFinaleOver:
		return time.Second, b.press(keyEnter)
	case viewUnknown:
	}
	return time.Second, nil
}

func (b *bot) press(keys string) error {
	if keys == "" {
		return nil
	}
	if !b.sleep(b.pace.key()) {
		return errParked
	}
	return b.send(keys)
}

func (b *bot) send(keys string) error {
	_, b.keysSentAtVersion, _ = b.scr.snapshot()
	b.keysSentAt = time.Now()
	if _, err := io.WriteString(b.keys, keys); err != nil {
		return errParked
	}
	return nil
}

func (b *bot) sleep(d time.Duration) bool {
	select {
	case <-b.stop:
		return false
	case <-time.After(d):
		return true
	}
}

func (b *bot) home() (time.Duration, error) {
	if b.seated {
		return 0, errors.New("play: back on the home screen, the seat is gone")
	}
	if b.host {
		return time.Second, b.press(keyNewGame)
	}
	select {
	case <-b.stop:
		return 0, errParked
	case <-b.table.ready:
	}
	return time.Second, b.press(keyJoinBrowser)
}

func (b *bot) join(lines []string) (time.Duration, error) {
	codeTyped := !b.codeTypedAt.IsZero()
	switch {
	case codeTyped && time.Since(b.codeTypedAt) > joinTimeout:
		return 0, errors.New("play: joining by code was refused: " + errorLine(lines))
	case codeTyped:
		return time.Second, nil
	case !strings.Contains(strings.Join(lines, "\n"), "Entering private lobby code"):
		return time.Second, b.press(keyEnterCode)
	}
	for _, r := range b.table.code {
		if err := b.press(string(r)); err != nil {
			return 0, err
		}
	}
	b.codeTypedAt = time.Now()
	return time.Second, b.press(keyEnter)
}

func errorLine(lines []string) string {
	for _, line := range lines {
		if _, msg, ok := strings.Cut(line, "Error: "); ok {
			return strings.Trim(msg, " │")
		}
	}
	return "no error on screen"
}

func (b *bot) lobby(lines []string) (time.Duration, error) {
	if !b.seated || b.lobbySince.IsZero() {
		b.seated, b.lobbySince = true, time.Now()
	}
	if b.host {
		code := parseLobbyCode(lines)
		if code == "" {
			return time.Second, nil
		}
		b.table.publish(code)
	}
	if b.readied || !b.mayReady(lines) {
		return time.Second, nil
	}
	b.readied = true
	return time.Second, b.press(keyReady)
}

func (b *bot) mayReady(lines []string) bool {
	if !b.host {
		return true
	}
	guests := guestCount(lines)
	tableIsFull := guests >= b.seats-1
	waitedLongEnough := guests > 0 && time.Since(b.lobbySince) > lobbyPatience
	return tableIsFull || waitedLongEnough
}

func (b *bot) gameOverScreen() (time.Duration, error) {
	b.settleWinningMove()
	firstVisit := b.leftGameOverAt.IsZero()
	if !firstVisit && time.Since(b.leftGameOverAt) < settleTimeout {
		return time.Second, nil
	}
	if firstVisit && b.host {
		b.stats.gameOver()
	}
	if !b.sleep(b.pace.think()) {
		return 0, errParked
	}
	b.leftGameOverAt = time.Now()
	return time.Second, b.send(keyEsc)
}

func (b *bot) settleWinningMove() {
	if b.pending == nil {
		return
	}
	b.stats.moved(time.Since(b.pending.at))
	b.pending = nil
}

func (b *bot) game(lines []string) (time.Duration, error) {
	b.forgetLobbyAndGameOver()
	t := parseCrazy(lines)
	if b.pending != nil && !b.settle(t) {
		return time.Second, nil
	}
	switch {
	case t.picker && t.myTurn:
		return b.confirmFirstSuit(t)
	case !t.myTurn:
		return time.Second, nil
	}
	return b.playTurn()
}

func (b *bot) forgetLobbyAndGameOver() {
	b.readied, b.leftGameOverAt, b.lobbySince = false, time.Time{}, time.Time{}
}

func (b *bot) confirmFirstSuit(t crazyTable) (time.Duration, error) {
	if !b.sleep(b.pace.key()) {
		return 0, errParked
	}
	b.pending = &pendingMove{at: time.Now(), hand: len(t.hand)}
	return time.Second, b.send(keyEnter)
}

func (b *bot) playTurn() (time.Duration, error) {
	if !b.sleep(b.pace.think()) {
		return 0, errParked
	}
	t := b.tableAfterThinking()
	if !t.myTurn || t.picker {
		return 0, nil
	}
	m := t.choose()
	if b.forceDraw {
		m = drawMove
	}
	b.pending = &pendingMove{at: time.Now(), hand: len(t.hand), awaitsSuitPicker: m.wild}
	return time.Second, b.send(m.keys)
}

func (b *bot) tableAfterThinking() crazyTable {
	lines, _, _ := b.scr.snapshot()
	return parseCrazy(lines)
}

func (b *bot) settle(t crazyTable) (freeToAct bool) {
	p := b.pending
	turnEndedOrHandChanged := !t.myTurn || len(t.hand) != p.hand
	switch {
	case p.awaitsSuitPicker && t.picker:
		b.pending = nil
		return true
	case !p.awaitsSuitPicker && turnEndedOrHandChanged:
		b.stats.moved(time.Since(p.at))
		b.pending, b.forceDraw = nil, false
		return true
	case time.Since(p.at) > settleTimeout:
		b.stats.notApplied()
		b.pending, b.forceDraw = nil, true
		return true
	}
	return false
}
