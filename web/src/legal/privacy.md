tty.cards is an SSH server that runs card games in your terminal, plus a small static
website. It is open source under the MIT licence, so every line that touches your data
is readable at <https://github.com/Pieczasz/tty-cards>. This policy describes what
that code actually does.

---

## 1. Who is responsible

The controller for the personal data described here is:

**Bartlomiej Piekarz**, a private individual based in the Netherlands.
Email for privacy requests and anything else in this policy: **privacy@tty.cards**.

This is a personal, non-commercial project run by one person. There is no company
behind it and no data protection officer, because processing at this scale does not
require one. If a postal address is needed for a formal request, ask by email and one
will be provided.

---

## 2. What we store, in one box

| What | Where | Why | How long |
|---|---|---|---|
| Username (2-16 characters, `A-Z a-z 0-9 _`), chosen by you | Database | It is your identity at the table and on the leaderboard | Until the account is deleted |
| SHA256 fingerprint of your SSH public key | Database | Logging you back in. **The key itself is never stored** | Until the account is deleted |
| Account created | Database | Support, abuse handling, and the 72-hour provisional rating period (section 11) | Until the account is deleted; `created_at` stays on the anonymised row |
| Last seen / key last used | Database | Support and abuse handling | Last seen is cleared on deletion; keys are hard-deleted |
| Elo rating and matches played, per game | Database | Ranked play and the leaderboard | Until the account is deleted |
| Match history: game, ranked or casual, your placement, your Elo change, timestamps | Database | Your profile, and recomputing ratings if something goes wrong | Kept after deletion, anonymised (section 10) |
| Your IP address | In memory only | Rate limiting, so one network cannot flood the server | One window: 1 second for SSH logins and sessions, 1 hour for new-account registration, 60 seconds for the API, and 1 minute after a refused connection, so that the log is not flooded |
| Which accounts have a live session right now | In memory only | The connection cap, and letting you reconnect to your seat | Until you disconnect |
| Server logs and traces (your network on every connect and disconnect: an IPv4 address in full, an IPv6 address reduced to its /64 prefix, and the full address in either case when a connection is refused or a session ends because of an error in the server; SSH client version, player id (a generated id that also contains the time the account was created), lobby codes; traces carry the player id, not the address or the username) | Log/trace store on the server | Diagnosing crashes and abuse | Logs 14 days, traces 48 hours; the newest 30 MB of each service's raw output stays on the server until newer output replaces it (section 4.4) |
| Backups of the database (everything above stored in it) | Archive files on the server, and an encrypted copy stored in the EU by Cloudflare (section 7) | Restoring the service after a disk failure or a mistake | 14 days |

We do not store your email address, your real name, your SSH private key, your
passwords (there are none), your chat messages (there is no chat), or any payment
details (the service is free).

---

## 3. The website (https://www.tty.cards)

The website is a set of static pages served by GitHub Pages behind Cloudflare.

- **It sets no cookies.** None, first- or third-party. It also uses no
  `localStorage`, no `sessionStorage`, no analytics, no tag manager, no advertising
  pixels, no social embeds, and no web fonts fetched from a third party: the page
  asks for whatever monospace font your device already has.
- The "who is on right now" panel calls `https://tty.cards/api/v1/stats` and
  `https://tty.cards/api/v1/leaderboard` from your browser, once when the panel
  scrolls into view and then every 30 seconds while the tab is visible. That request
  goes to our own server. Like any HTTP request it carries your IP address, which the
  server's rate limiter sees (in memory, for one minute). The nginx access log in
  front of that API does not record the address. The response contains only public
  leaderboard data and sends nothing about you.
- GitHub and Cloudflare keep their own operational logs (IP address, requested URL,
  user agent) in order to deliver the page. We do not control what they log and we do
  not receive analytics from either of them.

---

## 4. The game server (`ssh tty.cards`)

### 4.1 Your account

There is no sign-up form. Your SSH key is your account.

On your first connection the server stores the **SHA256 fingerprint** of the public
key your client offered, together with the **username** you connected as. The
username must be 2-16 characters from `A-Z`, `a-z`, `0-9` and `_`; you choose it, and
nothing checks whether it resembles your real name. A pseudonym is fine and
recommended. Your private key never leaves your machine, and the public key itself is
not stored either: only its fingerprint, which is what later connections are matched
against.

The server also records when the account was created, when it was last seen, and when
each key was last used.

### 4.2 Matches and ratings

For every match that finishes, the server stores the game, whether the lobby was
ranked or casual, each participant's placement, each participant's Elo change, and
the timestamps. It keeps one Elo rating and a played-match count per account per
game.

### 4.3 Held only in memory, never written down

- **Your IP address**, in the rate limiter: sliding-window counters keyed by your
  network (IPv6 addresses are collapsed to their /64 network, because a single
  subscriber is routinely handed 2^64 addresses, and to the /48 around it for a second,
  wider limit). Each entry lasts one window (1 second for SSH logins and sessions,
  1 hour for new-account registration, 60 seconds for the API, and 1 minute after a
  refused connection, so that the log is not flooded) and everything is lost on restart.
- **Who is connected**: a map of which account IDs currently have a live session. It
  exists so the server can enforce its connection cap and so that a reconnect finds
  your seat instead of forfeiting your match. It stores nothing besides that (no
  history or addresses) and it is empty again after a restart.
- **The live game itself**: the table, the hands, the chips. Discarded when the match
  ends; only the result described in 4.2 is written down.

### 4.4 Logs, traces and metrics

The server emits structured logs and OpenTelemetry traces to a self-hosted
Loki/Tempo/Prometheus stack on the same machine. These are for finding bugs and
abuse, and they are not published.

- **Logs** record your network on every connect and disconnect: an IPv4 address in
  full, an IPv6 address reduced to its /64 prefix (and in full when a connection is
  refused or a session ends because of an error in the server). They can also contain
  your SSH client's version string, your player id (a generated id that also contains
  the time the account was created; it identifies the account, not you), lobby codes,
  and what your session did. They do not contain your username or SSH fingerprint.
- **Traces** carry the SSH client version, terminal size, and your player id on
  database calls. They do not carry your username or your IP address.
- **A network can still be connected to an account.** For the 14 days they are kept, the
  logs can connect a network to a player id, and the database connects a player id to an
  account.
- **Metrics** are aggregate counters only (games started, sessions active, errors per
  endpoint). They carry no username and no address.

Server logs are retained for **14 days** and traces for **48 hours**, then deleted.
Apart from that store, the container software on the server keeps the raw output of each
service, which is where the same log lines start out. It is limited by size, not by age:
the newest 30 MB per service. When few people play, lines in it can be older than 14 days.

---

## 5. Lawful bases (GDPR Article 6)

- **Article 6(1)(b), performance of a contract**: your account, your match history
  and your ratings. You asked to play a ranked multiplayer game; those records are
  the game.
- **Article 6(1)(f), legitimate interests**: rate limiting, the connection cap, logs,
  traces and metrics. The interest is keeping a free service available and abuse-free
  for everyone playing on it. The data involved is minimal, short-lived and never
  used to build a profile of you, which is why we consider it balanced against your
  interests. You can object: see section 10.

We do not rely on consent for anything, because nothing here is optional
tracking, which is also why there is no cookie banner: there is nothing to consent
to.

---

## 6. What is public

By design, and for anyone, with no account:

- The in-game leaderboard shows **username, game and Elo rating**.
- The read-only JSON API at `https://tty.cards/api/v1/leaderboard` returns the same
  thing, and `https://tty.cards/api/v1/stats` returns aggregate counts (players
  online, hands in play, tables open).
- Other players at your table see your username and how you played.

Pick a username you are happy to be seen under. Changing it later means contacting us
(see section 10).

---

## 7. Recipients

We do not sell personal data, and we do not share it for advertising. It reaches:

- **Contabo GmbH** (Germany): hosts the virtual server that runs the game, its
  database, and the log, trace and metric stores, in a data centre in Germany, inside
  the EU. Acting as a processor under Contabo's data processing agreement.
- **GitHub, Inc.**: hosts the static website (GitHub Pages) and the source code.
- **Cloudflare, Inc.**: DNS and CDN in front of the website; forwards the email you
  send to `privacy@tty.cards`; and stores the off-site database backups described in
  section 9, in a storage bucket restricted to the EU. The archives are encrypted on the
  server before upload, and Cloudflare does not hold the key.
- **Google**: hosts the mailbox that email is forwarded to, under its own privacy policy.

The database, the logs and the traces all run on that one server. No third-party
analytics or monitoring service receives them.

---

## 8. Transfers outside the EEA

GitHub and Cloudflare are US companies and may process the request data described in
section 3 outside the EEA. Both offer data processing terms incorporating the European
Commission's **Standard Contractual Clauses**, which is the transfer mechanism we rely
on, alongside their own supplementary measures. Game data (accounts, matches, ratings,
logs) stays in the EU: on the server in Germany, and as backups in Cloudflare's EU
storage, which Cloudflare holds only in encrypted form.

---

## 9. Retention

| Data | Kept for |
|---|---|
| Account, ratings, keys | Until you delete the account (section 10), or the service shuts down |
| Match history | Kept after deletion, anonymised: it is the other players' history too |
| Server logs | 14 days; raw service output, the newest 30 MB per service whatever its age (section 4.4) |
| Database backups | 14 days, on the server and off-site alike: one is taken a day and the newest 14 are kept. A deleted account stays in older ones until they rotate out (section 10) |
| Traces | 48 hours |
| Aggregate metrics (no personal data) | 30 days |
| Rate-limiter counters | One window in memory: 1 second SSH logins and sessions, 1 hour registration, 60 seconds API, 1 minute after a refused connection |
| Live session and game state | Until you disconnect / the match ends |

If the service is shut down for good, the database is deleted.

---

## 10. Your rights

Under the GDPR you have the right to **access** your data, to **rectification** of
anything wrong, to **erasure**, to **restriction** of processing, to **data
portability**, and to **object** to processing based on legitimate interests
(section 5). You also have the right to lodge a **complaint with a supervisory
authority**. The operator is based in the Netherlands, so the lead authority is the
Dutch **Autoriteit Persoonsgegevens** (<https://autoriteitpersoonsgegevens.nl>); you may
equally complain to the data protection authority of the EU country you live or work
in, or where the issue happened.

**Deleting your account yourself.** Open your profile in the game (`p` from any
screen), press **`x`**, type `DELETE` and press enter. The confirmation spells out
what will happen and `esc` backs out of it. You have to leave any table you are
seated at first. The deletion runs there and then, and ends your SSH session.

It removes, permanently:

- **every SSH key fingerprint registered to the account.** Connecting again with the
  same key does not reopen it: it registers a brand-new account, from zero.
- **every rating**: the Elo and matches-played row for each game, so the account
  leaves the leaderboard immediately rather than at the next refresh.
- **your username and your last-seen timestamp.** The account row is renamed to
  `deleted_` plus the 32 hex digits of your account id, and the timestamp is cleared.

What stays is the **matches and their participation rows**, including yours. Those
same rows are the other players' match history and the record of the Elo they have
already won or lost, which is their data, not yours to erase. Your row is anonymised
instead of deleted: it stays attached to the renamed `deleted_<hex>` account, and
that is what those players' profiles show from then on. Nothing left in it names you:
the username, the key fingerprint and the rating are gone.

**Backups.** A deletion does not reach the backups taken before it: your account
stays in those until they rotate out: one is taken a day and the newest 14 are kept
(section 9). Backups are used only to restore the service after data loss or a break-in.
If one is restored while the current database can still be read, the accounts deleted
since the backup was taken are read from it and deleted again as part of the restore. If
the current database is lost, for example with the server's disk, the record of those
deletions is lost with it: an account deleted after the backup was taken is then back as
it was in the backup, and we cannot tell which accounts those are. If that happens to
yours, delete it again or write to us.

**If you can no longer log in** because the key is lost or the account is unreachable, email
**privacy@tty.cards** and say what you want done. The same address is the
route for every other right in this section: access, rectification, restriction,
portability, objection. To prove that an account is yours, sign a short message we
send you with the same SSH key. That is the only credential the account has.
Requests are answered within one month, as Article 12(3) requires.

---

## 11. Automated decision-making

There is none that produces legal effects or similarly significantly affects you
(Article 22). Nothing here decides anything about you outside the game.

The one automated calculation is your **Elo rating**, and it is worth stating plainly:

- Every account starts at **1500** per game.
- Only **ranked** lobbies move it. New lobbies are casual by default, and casual
  matches never change a rating.
- When a ranked match ends, every pair of players at the table is scored against
  each other with the standard Elo formula, the player who placed higher counting as
  the winner of that pair. The K-factor of 32 is shared out over the pairs, so a big
  table moves a rating about as much as a heads-up match. Shared places count as a
  draw. The rating is clamped to the range 100-4000.
- A player who **leaves** a ranked match before it ends never gains rating from it,
  and loses to every player who stayed.
- An account with fewer than **5 ranked matches** in that game, or created less than
  **72 hours** ago, is **provisional**: beating one earns an established player
  nothing, because a fresh SSH keypair is free and would otherwise be a free source of
  rating points. A provisional account's own rating still moves, so it settles onto a
  real number as it plays.
- The same two players can move each other's ratings in at most **3** ranked matches
  in 24 hours. Past that, their result against each other counts for nothing until a
  day has passed, so two friends cannot farm points from each other.

That is the whole of it. There is no scoring of you as a person, no advertising
profile, and no sharing of your rating beyond the public leaderboard.

---

## 12. Children

The service is not aimed at children. You must be at least **16 years old** to use
it, which matches the default age of consent under GDPR Article 8. If we learn that an
account belongs to someone younger, we will delete it.

---

## 13. Security

Everything between your terminal and the server goes over SSH, encrypted and
authenticated with your own key. There are no passwords to leak. The database and the
observability stack are not reachable from the internet; only the SSH port and the
read-only JSON API are exposed. Being a hobby project run by one person, this is a
best-effort promise and not a warranty: see the [Terms of Service](https://www.tty.cards/terms/).

If you find a vulnerability, please report it privately through GitHub
(<https://github.com/Pieczasz/tty-cards/security/advisories/new>), or by email to the
address in section 1, rather than demonstrating it at a table.

---

## 14. Changes to this policy

If this policy changes materially, the date at the top changes and the previous
version stays in the repository's git history, which is public. Continuing to play
after a change means the new version applies.

---

*This policy covers tty.cards as run by the operator named in section 1. If you run
your own copy of the open-source server, it does not cover your server.*
