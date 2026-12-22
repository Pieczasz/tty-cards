---
title: "Where the frames went"
description: "Profiling the tty.cards render path: thousands of allocations to draw a poker table, what pprof said about them, and the cache that turned out to be a security problem."
date: 2026-08-08
draft: false
---

Nobody complained about speed. The question was how many players fit on one VPS, and
that needs a number for what a drawn frame costs.

A frame is one `View()` call: the string a terminal gets after a keypress or a table
event. Go can count what one costs. The benchmark uses a real view on a real engine, at
120x40:

```go
// internal/tui/views/gameview/poker/bench_test.go
func BenchmarkPokerView_Render(b *testing.B) {
	for _, seats := range []int{2, 6, 9} {
		b.Run(fmt.Sprintf("seats=%d", seats), func(b *testing.B) {
			m := benchTable(b, seats)
			b.ReportAllocs()
			for b.Loop() {
				_ = m.View()
			}
		})
	}
}
```

Benchmark `View()`, not the helpers under it. A helper can get faster without the frame
noticing.

I give allocations here, not microseconds. They barely move between runs, even on a
busy laptop, and they are what the garbage collector has to clean up. The "before" numbers come from
commit `3c778ed`, the last one before this work, run with the same kind of benchmark.
There, a six-seat poker table cost 5,000 to 5,300 allocations per frame.

## Profiling

```sh
go test -run='^$' -bench=BenchmarkPokerView_Render -memprofile=mem.out \
  ./internal/tui/views/gameview/poker/
go tool pprof -sample_index=alloc_objects -top -cum mem.out
```

`alloc_objects` counts allocations instead of weighing them in bytes, which can reorder
the list completely. When one leaf looks suspicious, `-peek` with its name prints the
callers and their share. That separates "slow" from "called by everyone".

## 40% of the frame was whitespace

About 40% of that frame's allocations were lipgloss producing blank space.
`PlaceHorizontal` builds its padding one rune at a time, and measures each rune, because
it supports a custom fill. Every fill here is a space.

The replacement slices its padding out of one string made at startup:

```go
// internal/tui/styles/pad.go
const padCacheWidth = 512

var padCache = strings.Repeat(" ", padCacheWidth)

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	if n <= padCacheWidth {
		return padCache[:n]
	}
	return strings.Repeat(" ", n)
}
```

Slicing a string does not allocate. Centring a 12-line block went from 1,239
allocations to 2 (`BenchmarkPadCenter` runs both).

If you replace a library function, test against the library. A `rapid` property test
compares this one with lipgloss on random content, widths, heights and all nine
positions (`internal/tui/styles/pad_test.go`). There is a trap to catch: lipgloss
handles `Left` and `Right` as special cases that run opposite to its own centre formula,
so one tidy formula for all three mirrors the layout.

## Cards are pure functions

A rendered card depends on five small values, so it is rendered once per combination
and kept for the life of the process:

```go
// internal/tui/components/card.go
type cardKey struct {
	pack     Pack
	rank     deck.Rank
	suit     deck.Suit
	selected bool
	dark     bool
}

var cardCache sync.Map
```

A whole palette fits in one bool because `NewTheme(isDark)` picks every colour from a
light and dark pair. The key has a fixed, small set of values, so the map has a ceiling
and needs no eviction. The columns of an overlapping hand are cached the same way
(`internal/tui/components/fan.go`).

## The menus were worse

The home screen had no benchmark. It cost about 18,450 allocations, three and a half
times the poker table. 83% of them were `go-figure`, which draws the big banners and
parses the whole figlet font again on every call.

Titles now go through `styles.RenderFigureASCII`, which remembers each banner by text
and font (`internal/tui/styles/common.go`).

## The cache that was a vulnerability

The first version of that cache had a hole. The home screen also drew the player's own
name as a banner, through the same shared cache. Anyone with an SSH key can register a
name, so strangers were choosing the cache keys.

I had capped it at 512 entries, so it could not eat the memory. The cap was the
weak spot instead: fill it with 512 names, and any title not cached yet would parse the
font again on every frame, for everyone.

The rule now is that the shared cache takes only text written in the source. A name goes
through `RenderFigureUncached`, and each session remembers just its own:

```go
// internal/tui/views/home/home.go
func (m *model) nameBannerFor(name string, width, height int) string {
	key := nameBannerKey{name: name, width: width, height: height}
	if key != m.nameKey || m.nameBanner == "" {
		m.nameKey, m.nameBanner = key, styles.RenderFigureUncached(name, width, height)
	}
	return m.nameBanner
}
```

Before you add a cache, ask who picks the key. If the answer is a user, keep it in that
user's session.

The same library had a second surprise. In strict mode, `go-figure` calls `log.Fatal` on
any character outside printable ASCII. In a command-line tool that is an error message.
In a server it ends the process and every game in it. Usernames here are ASCII only, so
they could not trigger it, but the banners now use the non-strict mode, which draws a
`?` instead.

## 137 KiB per player, upstream

Allocations per frame were half of the capacity question. The other half was what one
SSH session keeps on the heap. That profile pointed past my code, into
[charmbracelet/ultraviolet](https://github.com/charmbracelet/ultraviolet), the terminal
layer under Bubble Tea v2.

Every `NewTerminalReader` builds its own table of key sequences and keeps it. Nothing
writes to the table afterwards, and with terminfo off it is identical every time. An SSH
server runs one Bubble Tea program per connection, so it holds one copy per player.

I measured it again in December 2026, on the version tty.cards uses with Bubble Tea
2.4.1: still 137 KiB per reader. That is roughly 140 MB at 1,000 players. I can't fix it
from my side, because the table is an unexported field filled in by the constructor.

I filed it with a patch that shares one table
([issue #197](https://github.com/charmbracelet/ultraviolet/issues/197),
[PR #199](https://github.com/charmbracelet/ultraviolet/pull/199)). The patch leaves out
the terminfo case on purpose: there the table depends on `TERM`, and on SSH the client
picks `TERM`. It is the same cache key problem as the banners.

Next to it was a plain bug. `Legacy`, `UseTerminfo` and the logger are copied inside the
constructor, so setting them afterwards never reaches the part that decodes keys
([issue #196](https://github.com/charmbracelet/ultraviolet/issues/196),
[PR #198](https://github.com/charmbracelet/ultraviolet/pull/198)). As of December 2026,
all four are still open.

## Then some of it came back

Allocations per frame at 120x40, measured on `3c778ed` and again in December 2026:

| frame | before | now |
| --- | --- | --- |
| Poker, 6 seats | 5,000 - 5,300 | 595 - 620 |
| Crazy Eights, 4 seats | 5,200 - 5,260 | 545 - 565 |
| Home screen | 18,450 | 170 - 185 |

The poker row was not a straight line. At the end of October that frame cost 660
allocations. In December I redesigned the table to draw the opponents as full cards when
there is room, and my first version found out whether there was room by drawing the whole
table and measuring it. At 120x40 with six seats it does not fit, so every frame drew the
table twice and threw the first one away. The frame was back up to about 1,340
allocations, and about 740 of them were for the picture nobody saw.

It looked right on screen. Running the August benchmark again is what showed the cost.

The fix is to ask a cheaper question first. The board and the player's own hand are
drawn once and shared by both attempts, and the opponents are only drawn as full cards
if there are enough rows for them:

```go
// internal/tui/views/gameview/poker/layout.go
func (m *model) fittingParts() tableParts {
	zones := m.seatZones()
	if !gameview.IsCompact(m.Global.Width, m.Global.Height) {
		table := m.renderBoardAndHero(artBoardAndHero)
		for _, l := range []layout{allArt, artBoardAndHero} {
			if l.artOpponents && !m.hasRowsForArtSeats(zones, table) {
				continue
			}
			if p := m.withOpponents(table, zones, l); m.fits(p) {
				return p
			}
		}
	}
	return m.withOpponents(m.renderBoardAndHero(allCompact), zones, allCompact)
}

// Drawing card art only to find it does not fit is most of the cost of a frame.
func (m *model) hasRowsForArtSeats(zones gameview.TableZones[seat], table tableParts) bool {
	artSeatRows := lg.Height(components.FaceDownCard(m.Global.Palette())) + seatTextRows
	sides := max(len(zones.Left), len(zones.Right)) * artSeatRows
	rows := max(lg.Height(table.center), sides) + lg.Height(table.hero)
	if len(zones.Top) > 0 {
		rows += artSeatRows + 1
	}
	return rows <= m.Global.Height
}
```

It is a few heights and some arithmetic. `fits` still has the final say,
because the check counts rows and not columns. If you decide on a layout by rendering
it, count how many you throw away.
