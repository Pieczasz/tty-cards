package leaderboard

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rankings(n int) []db.Ranking {
	out := make([]db.Ranking, 0, n)
	for i := range n {
		out = append(out, db.Ranking{
			UserID: testutil.UID(byte(i + 1)),
			Elo:    uint32(2000 - i),
			User:   db.User{ID: testutil.UID(byte(i + 1)), Username: fmt.Sprintf("player%02d", i+1)},
			Game:   db.Game{Name: "Poker"},
		})
	}
	return out
}

func board(t *testing.T, n int) *model {
	t.Helper()
	return &model{
		global:   router.GlobalContext{Theme: styles.NewTheme(true), Width: 100, Height: 40},
		rankings: rankings(n),
		filters:  []boardFilter{{label: filterAll}, {label: "Poker", slug: "poker"}, {label: "Uno", slug: "uno"}},
	}
}

func boardRows(t *testing.T) int {
	t.Helper()
	return board(t, 0).rowsPerPage()
}

func TestCycleFilter_AdvancesAndClearsRows(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t))
	m.filterIndex = 0

	next, cmd := m.cycleFilter(1)
	nm := next.(*model)
	assert.Equal(t, 1, nm.filterIndex)
	assert.Equal(t, "Poker", nm.filters[nm.filterIndex].label)
	assert.Nil(t, nm.rankings, "stale rows must not linger under a new filter")
	assert.Equal(t, 0, nm.page)
	assert.NotNil(t, cmd, "a filter change reloads from the repository")
	assert.Equal(t, "poker", nm.gameFilter())
}

func TestGoPage_StaysInsideLoadedPages(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t)*3)

	next, cmd := m.goPage(1)
	require.Nil(t, cmd, "page 2 is already loaded")
	nm := next.(*model)
	assert.Equal(t, 1, nm.page)

	next, cmd = nm.goPage(1)
	require.Nil(t, cmd)
	nm = next.(*model)
	assert.Equal(t, 2, nm.page)

	next, cmd = nm.goPage(1)
	assert.NotNil(t, cmd, "one more page past the rows held asks the repository")
	assert.Equal(t, 2, next.(*model).page, "page only advances after the fetch lands")
}

func TestGoPage_FetchesWhenTheNextPageIsMissing(t *testing.T) {
	t.Parallel()
	rows := boardRows(t)
	m := board(t, rows)

	next, cmd := m.goPage(1)
	nm := next.(*model)
	assert.True(t, nm.loading)
	assert.NotNil(t, cmd, "moving past the loaded window must request more rows")
	assert.Equal(t, rows*2, nm.rowsToFetch(1))
}

func TestGoPage_DoesNotRefetchAShortLastPage(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t)*2+3)
	m.page, m.exhausted = 1, true

	next, cmd := m.goPage(1)
	require.Nil(t, cmd, "short last page is already on hand")
	nm := next.(*model)
	assert.Equal(t, 2, nm.page)

	_, cmd = nm.goPage(1)
	assert.Nil(t, cmd, "and there is nothing past it")
}

func TestGoPage_StopsWhenExhausted(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t))
	m.exhausted = true

	next, cmd := m.goPage(1)
	require.Nil(t, cmd, "an exhausted feed must not re-query")
	assert.Equal(t, 0, next.(*model).page)
}

func TestRenderRankings_DrawsExactlyOnePage(t *testing.T) {
	t.Parallel()
	rows := boardRows(t)
	m := board(t, rows+5)
	m.exhausted = true
	m.page = 0

	out := tuitest.StripANSI(m.renderRankings(80))
	assert.Contains(t, out, "player01")
	assert.Contains(t, out, fmt.Sprintf("player%02d", rows))
	assert.NotContains(t, out, fmt.Sprintf("player%02d", rows+1),
		"page 1 must not spill into page 2")
	assert.Contains(t, out, "page 1/")

	m.page = 1
	out = tuitest.StripANSI(m.renderRankings(80))
	assert.Contains(t, out, fmt.Sprintf("player%02d", rows+1))
	assert.NotContains(t, out, "player01")
	assert.Contains(t, out, "page 2/")
}

func TestRowsToFetch_CapsAtMax(t *testing.T) {
	t.Parallel()
	m := board(t, db.MaxLeaderboardRows)
	rows := m.rowsPerPage()
	firstPageBeyond := (db.MaxLeaderboardRows + rows - 1) / rows
	require.GreaterOrEqual(t, firstPageBeyond*rows, len(m.rankings), "the page asked for is past every row held")
	assert.Equal(t, 0, m.rowsToFetch(firstPageBeyond),
		"a full window does not ask the repository again")
}

func TestGoPage_AnEmptyExhaustedBoardStaysPut(t *testing.T) {
	t.Parallel()
	m := board(t, 0)
	m.exhausted = true

	assert.Equal(t, 1, m.pageCount())
	_, cmd := m.goPage(1)
	assert.Nil(t, cmd, "nothing to fetch")
	assert.Zero(t, m.page)
}

func TestView_ShowsTheLoadingPagerWhilePaging(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t))
	m.loading = true

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "loading...")
	assert.Contains(t, out, "player01", "the page already held stays on screen")
}

func TestUpdate_TakesTheTerminalSize(t *testing.T) {
	t.Parallel()
	m := board(t, 0)

	_, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	assert.Nil(t, cmd)
	assert.Equal(t, 80, m.global.Width)
	assert.Equal(t, 24, m.global.Height)
}

func TestView_FitsTheTerminalAtEverySupportedSize(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m := &model{
				global:   router.GlobalContext{Theme: styles.NewTheme(true), Width: size.Width, Height: size.Height},
				rankings: rankings(db.MaxLeaderboardRows),
				filters:  []boardFilter{{label: filterAll}, {label: "Poker", slug: "poker"}},
			}

			out := m.View().Content

			assert.LessOrEqual(t, lg.Height(out), size.Height, "the board is taller than the terminal")
			assert.LessOrEqual(t, lg.Width(out), size.Width, "the board is wider than the terminal")
		})
	}
}

func TestRowsPerPage_PagesByWhatItDraws(t *testing.T) {
	t.Parallel()
	short := &model{
		global:   router.GlobalContext{Theme: styles.NewTheme(true), Width: 80, Height: 24},
		rankings: rankings(db.MaxLeaderboardRows),
		filters:  []boardFilter{{label: filterAll}},
	}
	tall := *short
	tall.global.Height = 50

	shortRows, tallRows := short.rowsPerPage(), tall.rowsPerPage()
	assert.Less(t, shortRows, maxRowsPerPage, "a stock terminal cannot hold a full page")
	assert.GreaterOrEqual(t, shortRows, minRowsPerPage)
	assert.Equal(t, maxRowsPerPage, tallRows, "a tall terminal still gets the full page")

	next, _ := short.goPage(1)
	assert.Equal(t, 1, next.(*model).page)
	assert.Contains(t, next.(*model).renderRankings(styles.InnerWidth(80)),
		fmt.Sprintf("ranks %d-%d", shortRows+1, shortRows*2))
}

type fakeUsers struct {
	best func(ctx context.Context, limit int, gameName string) ([]db.Ranking, error)
}

func (f fakeUsers) BestPlayers(ctx context.Context, gameName string, limit int) ([]db.Ranking, error) {
	return f.best(ctx, limit, gameName)
}

func TestNew_BuildsAFilterPerCatalogGame(t *testing.T) {
	t.Parallel()

	m, ok := New(router.GlobalContext{Games: catalog.Modules(catalog.Games)}, nil).(*model)
	require.True(t, ok)

	require.Len(t, m.filters, 1+len(catalog.Games))
	assert.Equal(t, filterAll, m.filters[0].label, "the unfiltered view is the default")
	for i, e := range catalog.Games {
		assert.Equal(t, e.Name, m.filters[i+1].label)
		assert.Equal(t, e.Slug, m.filters[i+1].slug)
	}
	assert.Empty(t, m.gameFilter(), "index 0 means every game, which is the empty slug")
}

func TestInit_AsksForAFullPageOfEveryGame(t *testing.T) {
	t.Parallel()

	var gotLimit int
	var gotGame string
	m := New(router.GlobalContext{}, fakeUsers{
		best: func(_ context.Context, limit int, gameName string) ([]db.Ranking, error) {
			gotLimit, gotGame = limit, gameName
			return rankings(3), nil
		},
	})

	cmd := m.Init()
	require.NotNil(t, cmd)
	msg, ok := cmd().(loadedMsg)
	require.True(t, ok)

	assert.Equal(t, maxRowsPerPage+1, gotLimit, "the row past the page tells whether there is more")
	assert.Empty(t, gotGame, "the default filter is every game")
	assert.Equal(t, 0, msg.wantPage)
	assert.Len(t, msg.rankings, 3)
	assert.NoError(t, msg.err)
}

func TestUpdate_ANilEmptyAnswerIsAnEmptyBoard(t *testing.T) {
	t.Parallel()

	m := New(router.GlobalContext{Width: 80, Height: 24}, fakeUsers{
		best: func(context.Context, int, string) ([]db.Ranking, error) { return nil, nil },
	})
	require.Contains(t, tuitest.StripANSI(m.View().Content), "Loading leaderboard", "before the answer lands")

	m, _ = m.Update(m.Init()())

	out := tuitest.StripANSI(m.View().Content)
	assert.NotContains(t, out, "Loading leaderboard")
	assert.Contains(t, out, "No players have ranked yet.")
}

func TestUpdate_DiscardsAResponseForAFilterAlreadyCycledPast(t *testing.T) {
	t.Parallel()

	m := board(t, 0)
	m.filterIndex = 0
	m.board = fakeUsers{
		best: func(context.Context, int, string) ([]db.Ranking, error) { return nil, nil },
	}

	press := func(m *model) *model {
		next, _ := m.Update(tuitest.Key("g"))
		return next.(*model)
	}
	m = press(m)
	require.Equal(t, "poker", m.gameFilter())
	m = press(m)
	require.Equal(t, "uno", m.gameFilter())

	uno := rankings(2)
	uno[0].User.Username = "uno_player"
	poker := rankings(5)
	poker[0].User.Username = "poker_player"

	next, _ := m.Update(loadedMsg{rankings: uno, gameSlug: "uno"})
	m = next.(*model)
	require.Len(t, m.rankings, 2)

	next, cmd := m.Update(loadedMsg{rankings: poker, gameSlug: "poker"})
	m = next.(*model)

	assert.Nil(t, cmd)
	require.Len(t, m.rankings, 2, "the stale filter's rows must not replace the current ones")
	assert.Equal(t, "uno_player", m.rankings[0].User.Username)
	assert.False(t, m.loading, "the live response already cleared the spinner")
}

func TestUpdate_Loaded(t *testing.T) {
	t.Parallel()

	t.Run("a short page means there is nothing left to fetch", func(t *testing.T) {
		t.Parallel()
		m := board(t, 0)
		m.loading = true

		next, _ := m.Update(loadedMsg{rankings: rankings(3)})
		nm := next.(*model)

		assert.False(t, nm.loading)
		assert.True(t, nm.exhausted, "no row past the page is the end of the feed")
		assert.Equal(t, 0, nm.page)
	})

	t.Run("the hard cap also exhausts the feed", func(t *testing.T) {
		t.Parallel()
		m := board(t, 0)

		next, _ := m.Update(loadedMsg{rankings: rankings(db.MaxLeaderboardRows)})

		assert.True(t, next.(*model).exhausted, "pagination must stop at the cap")
	})

	t.Run("the cursor is clamped to what actually arrived", func(t *testing.T) {
		t.Parallel()
		m := board(t, 0)

		next, _ := m.Update(loadedMsg{rankings: rankings(2), wantPage: 5})

		assert.Equal(t, 0, next.(*model).page)
	})

	t.Run("an error is kept for the error screen", func(t *testing.T) {
		t.Parallel()
		m := board(t, 0)
		m.loading = true

		next, cmd := m.Update(loadedMsg{err: errors.New("query failed")})
		nm := next.(*model)

		assert.Nil(t, cmd)
		assert.False(t, nm.loading)
		require.Error(t, nm.err)
		assert.False(t, nm.exhausted, "a failure says nothing about how much data exists")
	})
}

func TestUpdate_Keys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		key        string
		wantFilter int
		wantPage   int
	}{
		{name: "g cycles forward", key: "g", wantFilter: 1},
		{name: "right cycles forward", key: "right", wantFilter: 1},
		{name: "l cycles forward", key: "l", wantFilter: 1},
		{name: "left wraps backwards", key: "left", wantFilter: 2},
		{name: "h wraps backwards", key: "h", wantFilter: 2},
		{name: "down pages forward", key: "down", wantPage: 1},
		{name: "j pages forward", key: "j", wantPage: 1},
		{name: "pgdown pages forward", key: "pgdown", wantPage: 1},
		{name: "up at the top stays put", key: "up", wantPage: 0},
		{name: "k at the top stays put", key: "k", wantPage: 0},
		{name: "pgup at the top stays put", key: "pgup", wantPage: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := board(t, boardRows(t)*2)

			next, _ := m.Update(tuitest.Key(tt.key))
			nm := next.(*model)

			assert.Equal(t, tt.wantFilter, nm.filterIndex)
			assert.Equal(t, tt.wantPage, nm.page)
		})
	}
}

func TestUpdate_NavigationKeysStillNavigate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		key  string
		want router.Route
	}{
		{key: "f", want: router.RouteLobbyJoin},
		{key: "p", want: router.RouteProfile},
		{key: "n", want: router.RouteLobbyCreate},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()
			m := board(t, 0)
			next, cmd := m.Update(tuitest.Key(tt.key))

			assert.Equal(t, 0, next.(*model).filterIndex)
			require.NotNil(t, cmd)
			msg, ok := cmd().(router.ChangeViewMsg)
			require.True(t, ok)
			assert.Equal(t, tt.want, msg.ViewName)
		})
	}
}

func TestUpdate_UnboundKeyDoesNothing(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t))

	next, cmd := m.Update(tuitest.Key("z"))

	assert.Nil(t, cmd)
	assert.Zero(t, next.(*model).page)
	assert.Zero(t, next.(*model).filterIndex)
}

func TestGoPage_CannotPageBeforeTheFirstPage(t *testing.T) {
	t.Parallel()
	m := board(t, boardRows(t)*2)

	next, cmd := m.goPage(-1)

	assert.Nil(t, cmd, "paging back from page 1 must not re-query")
	assert.Equal(t, 0, next.(*model).page)
}

func TestRenderStateMessages(t *testing.T) {
	t.Parallel()

	t.Run("error", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, board(t, 0).renderError(), "Unable to load leaderboard")
	})

	t.Run("loading", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, board(t, 0).renderLoading(), "Loading leaderboard")
	})

	t.Run("empty, unfiltered", func(t *testing.T) {
		t.Parallel()
		m := board(t, 0)
		m.filterIndex = 0
		assert.Contains(t, m.renderEmpty(), "No players have ranked yet.")
	})

	t.Run("empty, filtered", func(t *testing.T) {
		t.Parallel()
		m := board(t, 0)
		m.filterIndex = 1
		assert.Contains(t, m.renderEmpty(), "No rankings for Poker yet.")
	})
}

func TestView_FitsTheTerminalInEveryContentState(t *testing.T) {
	t.Parallel()

	states := map[string]func(m *model) *model{
		"a full page of rows": func(m *model) *model {
			m.rankings = rankings(db.MaxLeaderboardRows)
			return m
		},
		"loading": func(m *model) *model { m.loading = true; return m },
		"empty": func(m *model) *model {
			m.rankings = []db.Ranking{}
			m.filterIndex = 1
			return m
		},
		"an error": func(m *model) *model { m.err = errors.New("query failed"); return m },
	}

	for _, size := range tuitest.FitSizes {
		for stateName, apply := range states {
			t.Run(size.Name+"/"+stateName, func(t *testing.T) {
				t.Parallel()
				m := apply(&model{
					global:  router.GlobalContext{Theme: styles.NewTheme(true), Width: size.Width, Height: size.Height},
					filters: []boardFilter{{label: filterAll}, {label: "Poker", slug: "poker"}},
				})

				out := m.View().Content

				assert.LessOrEqual(t, lg.Height(out), size.Height, "taller than the terminal")
				assert.LessOrEqual(t, lg.Width(out), size.Width, "wider than the terminal")
			})
		}
	}
}

func TestRenderPlayerRow_HighlightsTheViewer(t *testing.T) {
	t.Parallel()
	m := board(t, 3)
	m.global.Player = lobby.NewPlayer(&db.User{ID: testutil.UID(2)})
	tbl := m.table(80, 3)

	mine := m.renderPlayerRow(tbl, 1, m.rankings[1])
	theirs := m.renderPlayerRow(tbl, 0, m.rankings[0])

	assert.NotEqual(t, tuitest.StripANSI(mine), mine, "the viewer's own row is styled")
	assert.Equal(t, tuitest.StripANSI(theirs), theirs, "another player's row is plain")
	assert.Contains(t, tuitest.StripANSI(mine), "player02")
}

func TestCycleFilter_StillPagesAt80x24(t *testing.T) {
	t.Parallel()

	all := rankings(100)
	m := board(t, 0)
	m.global.Width, m.global.Height = 80, 24
	m.board = fakeUsers{
		best: func(_ context.Context, limit int, _ string) ([]db.Ranking, error) {
			return all[:min(limit, len(all))], nil
		},
	}
	require.Less(t, m.rowsPerPage(), maxRowsPerPage, "the bug needs a page shorter than the cap")

	next, cmd := m.cycleFilter(1)
	require.NotNil(t, cmd)
	next, _ = next.(*model).Update(cmd())
	nm := next.(*model)
	require.False(t, nm.exhausted, "a full answer is not the end of the feed")

	next, _ = nm.goPage(1)
	assert.Equal(t, 1, next.(*model).page, "the second page has to be reachable")
}

func TestView_RowsLineUpUnderTheHeader(t *testing.T) {
	t.Parallel()
	sizes := append([]tuitest.Size{{Name: "100x30", Width: 100, Height: 30}}, tuitest.FitSizes...)
	for _, size := range sizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			ranks := rankings(3)
			ranks[2].Elo = 987
			m := &model{
				global:   router.GlobalContext{Theme: styles.NewTheme(true), Width: size.Width, Height: size.Height},
				rankings: ranks,
				filters:  []boardFilter{{label: filterAll}},
			}

			out := tuitest.StripANSI(m.View().Content)
			header := -1
			var rows []int
			for line := range strings.SplitSeq(out, "\n") {
				before, _, found := strings.Cut(line, " | ")
				if !found {
					continue
				}
				col := lg.Width(before)
				switch {
				case strings.Contains(line, "Rank"):
					header = col
				case strings.Contains(line, "| player"):
					rows = append(rows, col)
				}
			}
			require.GreaterOrEqual(t, header, 0, "no header line in:\n%s", out)
			require.Len(t, rows, len(ranks), out)
			for i, col := range rows {
				assert.Equal(t, header, col, "row %d is off the header's separator:\n%s", i+1, out)
			}
		})
	}
}

func TestUpdate_GrowingTheTerminalOnTheLastPageStaysOnAPage(t *testing.T) {
	t.Parallel()
	m := board(t, 60)
	m.exhausted = true
	m.global.Width, m.global.Height = 80, 24
	m.page = m.pageCount() - 1
	last := m.page

	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	require.Less(t, m.page, last)
	assert.Contains(t, m.View().Content, "player60")
}

func boardOf(t *testing.T, players, width, height int) *model {
	t.Helper()
	all := rankings(players)
	m := board(t, 0)
	m.global.Width, m.global.Height = width, height
	m.board = fakeUsers{best: func(_ context.Context, limit int, _ string) ([]db.Ranking, error) {
		return all[:min(limit, len(all))], nil
	}}
	_, _ = m.Update(m.Init()())
	return m
}

func (m *model) nextPage(t *testing.T) string {
	t.Helper()
	if _, cmd := m.Update(tuitest.Key("down")); cmd != nil {
		_, _ = m.Update(cmd())
	}
	return tuitest.StripANSI(m.View().Content)
}

func TestPager_StatesATotalOnlyOnceEveryRankIsLoaded(t *testing.T) {
	t.Parallel()
	m := boardOf(t, 45, 120, 50)

	first := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, first, "page 1 · ranks 1-20, more below")
	assert.NotContains(t, first, "of 20")

	assert.Contains(t, m.nextPage(t), "page 2 · ranks 21-40, more below")
	assert.Contains(t, m.nextPage(t), "page 3/3 · ranks 41-45 of 45")
}

func TestPager_PagingDownSkipsNoRank(t *testing.T) {
	t.Parallel()
	for _, height := range []int{20, 24, 30, 40, 50} {
		t.Run(strconv.Itoa(height), func(t *testing.T) {
			t.Parallel()
			const players = 45
			m := boardOf(t, players, 120, height)

			seen := map[string]struct{}{}
			out := tuitest.StripANSI(m.View().Content)
			for range players {
				for _, name := range regexp.MustCompile(`player\d\d`).FindAllString(out, -1) {
					seen[name] = struct{}{}
				}
				out = m.nextPage(t)
			}

			assert.Len(t, seen, players)
		})
	}
}

func TestPager_AFullLastPageDoesNotPromiseMore(t *testing.T) {
	t.Parallel()
	m := boardOf(t, 20, 120, 50)

	assert.Contains(t, tuitest.StripANSI(m.View().Content), "page 1/1 · ranks 1-20 of 20")
}

func TestPager_FitsTheSmallestTerminal(t *testing.T) {
	t.Parallel()
	m := boardOf(t, db.MaxLeaderboardRows, styles.MinWidth, styles.MinHeight)

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, ", more below")
	assert.LessOrEqual(t, lg.Width(out), styles.MinWidth)
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight)
}
