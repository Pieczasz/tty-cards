# tty.cards

[![Go Version](https://img.shields.io/github/go-mod/go-version/Pieczasz/tty-cards)](https://go.dev/)
[![License](https://img.shields.io/github/license/Pieczasz/tty-cards)](./LICENSE)
[![Build Status](https://img.shields.io/github/actions/workflow/status/Pieczasz/tty-cards/test.yml?branch=main)](https://github.com/Pieczasz/tty-cards/actions)

**Multiplayer card games over SSH.** Nothing to install or sign up for.

```
ssh tty.cards
```

Your SSH key is your account. The name you log in with the first time is yours
from then on (`ssh you@tty.cards`; 2 to 16 letters, digits or underscores). You
get a full terminal UI, a list of open lobbies, and real people on the other side
of the felt.

If it says `Permission denied (publickey)`, you have no key yet. Run `ssh-keygen`,
press enter at every question, and try again. Keep that key: a new one is a new account.

<p align="center"><img src="docs/img/finale.gif" alt="The last hand of a poker match, then the finale: the podium rises, an ace turns over, confetti falls and the final standings appear" width="760"></p>

<table>
  <tr>
    <td><img src="docs/img/crazy-eights.png" alt="A four-player Crazy Eights table with the ten of hearts picked from a hand of seven"></td>
    <td><img src="docs/img/uno.png" alt="A four-player Uno table with a red five on the discard pile and a red Reverse picked"></td>
  </tr>
  <tr>
    <td><img src="docs/img/poker.png" alt="Four-player Texas Hold'em on the flop, with 1000 chips in the pot"></td>
    <td><img src="docs/img/hearts-scoreboard.png" alt="The Hearts scoreboard between hands, with the last trick and the totals"></td>
  </tr>
  <tr>
    <td><img src="docs/img/home.png" alt="The home screen, welcoming alice"></td>
    <td><img src="docs/img/finale.png" alt="The winner's finale: YOU WON over a podium, with confetti in the air"></td>
  </tr>
</table>

## The games

| Game | Seats | The short version |
|---|---|---|
| **Crazy Eights** | 2-6 | Match the rank or the suit. An eight is wild and names the next suit. First empty hand wins. |
| **Poker** (Texas Hold'em) | 2-9 | No-limit, 10 hands, 1000 chips, blinds 25/50, real side pots. Most chips at the end wins. |
| **Uno** | 2-10 | Match color, number or symbol. Skips, Reverses and the draw cards do what you expect. |
| **Hearts** | 4 | Pass three, 2♣ leads, follow suit, dodge the hearts and the queen of spades. Or shoot the moon. When someone reaches 100, the lowest score wins. |
| **Gin Rummy** | 2 | Draw, meld, discard. Knock at 10 deadwood or less, go gin at 0, get undercut on a tie. Played to 100. |

Every table is **casual** (history only) or **ranked** (Elo). Create one, share
its 8-character code or make it public so anyone can find it. The game starts once
everyone has pressed `r` for ready.

### House rules

Card games have a hundred variants. These are the ones this server plays.

**Crazy Eights and Uno**
- Drawing ends your turn. The card you drew waits until your next one.
- You may draw even when you could play.
- When the stock and the discard pile are both used up, a draw is a pass. Once every
  seat passes in a row, the hand ends and the fewest cards wins (a tie is a draw).
- Crazy Eights deals seven cards at every table size and never opens on an eight.
- Uno never opens on a wild. There is no "UNO!" call and no challenge: a Wild
  Draw Four is simply refused while you hold a card of the current color.
- Everyone behind the winner is placed by cards left. In Uno, a Draw Two or Wild
  Draw Four played as the last card is drawn before counting.
- An opening Skip or Draw Two in Uno hits the first player, and an opening Reverse
  turns the direction round.
- Heads-up Uno: a Reverse acts as a Skip, and a Draw Two or Wild Draw Four hands
  the turn straight back to whoever played it.

**Poker**
- A match is ten hands, or until one player has every chip.
- Equal stacks at the end share a place, and so do players who go out on the same hand.
- The button always moves to the next player with chips, so when someone goes out
  you may post the big blind twice in a row, or skip it.
- When checking is free you cannot fold, and all-in asks once before it shoves.

**Hearts**
- The pass goes round the table one seat at a time. It goes left, right, across, then
  not at all, and starts over.
- No hearts and no queen of spades on the first trick, unless you hold nothing else.
- The queen of spades does not break hearts; only a heart does.
- Shooting the moon charges everyone else 26, and the scoreboard says who did it.
- The last trick of each hand stays on screen with the scoreboard.
- A tie for the lowest score at the end shares first place.
- Hearts needs all four seats: one player leaving ends the match, and only the
  leaver's rating moves. Your profile lists it as unfinished.

**Gin Rummy**
- No first-turn upcard offer. The first player simply draws from the stock or takes the upcard.
- Bonuses: 25 for gin, 25 for an undercut, nothing else (no big gin, no box bonus).
- A knock is scored the way a sensible knocker would lay it down: least deadwood
  first, then whatever leaves the defender the most after layoffs. Gin blocks layoffs.
- A hand with two cards left in the stock, or 100 turns of passing the upcard back and forth, is a wall: no score.
- The first player alternates each hand. A match stops after 50 hands, with the leader winning
  (level on points is a draw).
- Hands are sorted, and your current deadwood is always on screen.

### At every table

- **30 seconds a turn**, 45 for the Hearts pass and 60 to deal the next hand.
  When it runs out the server plays a safe move for you:
  poker checks or folds, Crazy Eights and Uno draw, Hearts passes its most
  dangerous cards and plays its first legal card, Gin draws from the stock, then
  goes gin if it can or sheds its priciest deadwood.
- **Three missed turns in a row loses the seat.** You land on the home screen
  with a notice; your session stays open.
- **esc asks before you forfeit.** Only `y` leaves.
- **A dropped connection holds your seat for 90 seconds.** The server plays your turns
  meanwhile and none of them counts as missed. Reconnect and you are back mid-hand;
  make a move, and the next drop is held the same way.
- **One session per account.** Log in again and the old session ends, its
  terminal restored and told why.
- **5 minutes without input closes a session**, with a one-line notice. Waiting
  at a table keeps you for up to 30 minutes; a game in progress never times out.

### Ranked play

Each game has its own rating. It starts at 1500 and moves after every ranked match, never
mid-match.

- Every seat is compared with every other seat. At an even 4-seat table the
  winner gains about 16, second about 5, third loses about 5, last about 16.
- Leaving a ranked match never raises your rating. A leaver pays every player
  who stayed. The exception is poker: once you are out of chips you may go, and
  you keep the place you finished in.
- You are provisional for your first 5 ranked matches of a game and your first 72 hours.
  An established player gains nothing from beating a provisional one.
- Once two accounts have shared 3 ranked matches in 24 hours (any game) that moved
  either one's rating, they exchange nothing with each other, and everyone else at
  the table is rated as normal.

## How it works

```
                     ┌──────────────────────── one Go process ───────────────────────┐
 ssh ──► nginx :22 ──┼─► Wish SSH ──► Bubble Tea UI ──► lobby ──► game engine + rules │──► Postgres
 https ► nginx :443 ─┼─► /api/ read-only stats                                       │    (users, ratings,
                     └───────────────────────────────────────────────────────────────┘     match history)
```

- **One process holds every table.** Live games are in memory: no Redis, no
  message queue. Postgres keeps only what has to outlive a restart.
- **The rules know nothing about terminals.** Each game is a `game.Rules`
  implementation driven by one engine; the UI is a separate Bubble Tea view.
  Adding a game is one rules package, one view and one catalog entry.
- **Nothing can hold a table hostage.** Turn clocks, a reconnect grace period,
  a documented lock order, and a graceful drain on deploy so a restart never
  silently eats a match.
- Built with [Wish](https://github.com/charmbracelet/wish),
  [Bubble Tea](https://github.com/charmbracelet/bubbletea) and
  [Lip Gloss](https://github.com/charmbracelet/lipgloss), with OpenTelemetry
  into Grafana, Loki, Tempo and Prometheus.

## Run your own

The whole stack (server, Postgres, nginx with Let's Encrypt, and the
observability services) is one compose file sized for a 12 GB / 6-core VPS,
with about 8 GiB of memory limits in total.

```bash
cp .env.example .env    # set DB_PASSWORD and GRAFANA_ADMIN_PASSWORD, each: openssl rand -hex 32
docker compose up -d --build
ssh -p 22 you@localhost
```

Just the server, against a local Postgres 18 with an empty database named `tty_cards`:

```bash
export DB_PASSWORD=PASSWORD    # the server reads the DB_* variables, make migrate-up reads DB_DSN
export DB_DSN="postgres://postgres:$DB_PASSWORD@localhost:5432/tty_cards?sslmode=disable"
make install-tools migrate-up build
PROXY_PROTOCOL=false ./bin/server
ssh -p 6969 you@localhost      # in another terminal
```

`./scripts/dev-session.sh` opens four players (alice, bob, carol, dave) in a tmux
session, each with its own key in `~/.ssh/tty-cards-dev` (created on first run), which
is the quickest way to play against yourself. `TC_PLAYERS="alice bob"` picks fewer. It
connects to port 22, the compose stack; `TC_PORT=6969` reaches a server run on its own.

Deploying for real: [`docs/operations.md`](docs/operations.md).

## Development

```bash
make test-short        # unit tests, no Docker
make test              # the same and the slow ones test-short skips
make test-integration  # Postgres via testcontainers (needs Docker)
make lint              # golangci-lint, both build tags
make ci                # what CI runs: fmt, fix, lint, deadcode, semgrep, 95% coverage gate, build
```

Design notes, invariants and the reasoning behind the non-obvious choices are in
[`docs/`](docs/README.md). Contributing: [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md).
Security reports: [`docs/SECURITY.md`](docs/SECURITY.md).

## License

MIT. See [LICENSE](LICENSE).
