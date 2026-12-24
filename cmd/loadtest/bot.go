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
	recordMove(rtt time.Duration)
	recordUnappliedMove()
	recordGame()
	fail(err error)
}

const (
	pollInterval  = time.Second
	settleTimeout = 5 * time.Second
	joinTimeout   = 15 * time.Second
	lobbyPatience = 60 * time.Second

	// The server drops enter and esc for 400ms after a picker or a result comes up.
	unreadScreenPause = 450 * time.Millisecond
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
		if b.serverHasReadLastKeys(version) {
			if err := b.step(lines); err != nil {
				b.park(err)
				return
			}
		}
		select {
		case <-b.stop:
			return
		case <-changed:
		case <-time.After(pollInterval):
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

func (b *bot) step(lines []string) error {
	switch classify(lines) {
	case viewHome:
		return b.leaveHome()
	case viewCreate:
		return b.press(createKey(lines, b.seats))
	case viewJoin:
		return b.joinByCode(lines)
	case viewLobby:
		return b.waitInLobby(lines)
	case viewLobbyLeave, viewForfeit:
		return b.press(keyDecline)
	case viewGame:
		return b.playGame(lines)
	case viewGameOver:
		return b.leaveGameOver()
	case viewFinale:
		b.settleWinningMove()
		return b.press(keySkip)
	case viewFinaleOver:
		return b.press(keyEnter)
	case viewUnknown:
	}
	return nil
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

func (b *bot) leaveHome() error {
	if b.seated {
		return errors.New("play: back on the home screen, the seat is gone")
	}
	if b.host {
		return b.press(keyNewGame)
	}
	select {
	case <-b.stop:
		return errParked
	case <-b.table.ready:
	}
	return b.press(keyJoinBrowser)
}

func (b *bot) joinByCode(lines []string) error {
	codeTyped := !b.codeTypedAt.IsZero()
	switch {
	case codeTyped && time.Since(b.codeTypedAt) > joinTimeout:
		return errors.New("play: joining by code was refused: " + errorLine(lines))
	case codeTyped:
		return nil
	case !strings.Contains(strings.Join(lines, "\n"), "Entering private lobby code"):
		return b.press(keyEnterCode)
	}
	for _, r := range b.table.code {
		if err := b.press(string(r)); err != nil {
			return err
		}
	}
	b.codeTypedAt = time.Now()
	return b.press(keyEnter)
}

func errorLine(lines []string) string {
	for _, line := range lines {
		if _, msg, ok := strings.Cut(line, "Error: "); ok {
			return strings.Trim(msg, " │")
		}
	}
	return "no error on screen"
}

func (b *bot) waitInLobby(lines []string) error {
	if !b.seated || b.lobbySince.IsZero() {
		b.seated, b.lobbySince = true, time.Now()
	}
	if b.host {
		code := parseLobbyCode(lines)
		if code == "" {
			return nil
		}
		b.table.publish(code)
	}
	if b.readied || !b.mayReady(lines) {
		return nil
	}
	b.readied = true
	return b.press(keyReady)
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

func (b *bot) leaveGameOver() error {
	b.settleWinningMove()
	firstVisit := b.leftGameOverAt.IsZero()
	if !firstVisit && time.Since(b.leftGameOverAt) < settleTimeout {
		return nil
	}
	if firstVisit && b.host {
		b.stats.recordGame()
	}
	if !b.sleep(max(b.pace.think(), unreadScreenPause)) {
		return errParked
	}
	b.leftGameOverAt = time.Now()
	return b.send(keyEsc)
}

func (b *bot) settleWinningMove() {
	if b.pending == nil {
		return
	}
	b.stats.recordMove(time.Since(b.pending.at))
	b.pending = nil
}

func (b *bot) playGame(lines []string) error {
	b.forgetLobbyAndGameOver()
	t := parseCrazy(lines)
	if b.pending != nil && !b.settle(t) {
		return nil
	}
	switch {
	case t.picker && t.myTurn:
		return b.confirmFirstSuit(t)
	case !t.myTurn:
		return nil
	}
	return b.playTurn()
}

func (b *bot) forgetLobbyAndGameOver() {
	b.readied, b.leftGameOverAt, b.lobbySince = false, time.Time{}, time.Time{}
}

func (b *bot) confirmFirstSuit(t crazyTable) error {
	if !b.sleep(max(b.pace.key(), unreadScreenPause)) {
		return errParked
	}
	b.pending = &pendingMove{at: time.Now(), hand: len(t.hand)}
	return b.send(keyEnter)
}

func (b *bot) playTurn() error {
	if !b.sleep(b.pace.think()) {
		return errParked
	}
	t := b.tableAfterThinking()
	if !t.myTurn || t.picker {
		return nil
	}
	m := t.choose()
	if b.forceDraw {
		m = drawMove
	}
	b.pending = &pendingMove{at: time.Now(), hand: len(t.hand), awaitsSuitPicker: m.wild}
	return b.send(m.keys)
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
		b.stats.recordMove(time.Since(p.at))
		b.pending, b.forceDraw = nil, false
		return true
	case time.Since(p.at) > settleTimeout:
		b.stats.recordUnappliedMove()
		b.pending, b.forceDraw = nil, true
		return true
	}
	return false
}
