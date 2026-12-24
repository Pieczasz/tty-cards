# The tty.cards website

The static site behind <https://www.tty.cards>: the landing page, the engineering
blog, and the privacy policy and terms. The game itself is the Go server in the rest
of this repository; this directory is not part of the Go module.

Astro and Tailwind, `output: "static"`, no server runtime. The only thing the pages
talk to is the game server's read-only stats API (`https://tty.cards/api/v1/stats`
and `/v1/leaderboard`, served by `internal/httpapi`), fetched from the browser by
`src/components/LiveStats.astro`.

## Working on it

Node 26 (`.nvmrc`) and pnpm 12 (the `packageManager` pin in `package.json`).

```sh
pnpm install
pnpm dev        # http://localhost:4321
pnpm lint       # biome check .
pnpm fmt        # biome check --write .
pnpm check      # astro check
pnpm build      # -> dist/
pnpm preview    # serve dist/
```

Run these from `web/`, not the repository root.

To point the live panel at a local server instead of production:

```sh
PUBLIC_API_BASE=http://localhost:6970 pnpm dev
```

## Layout

```text
src/pages/         routes: /, /blog/, /privacy/, /terms/, 404, rss.xml
src/content/blog/  blog posts (markdown, schema in src/content.config.ts)
src/legal/         the privacy policy and terms, the only copy of either
src/components/    TerminalWindow, LiveTerminal, LiveStats, CardFan, SshCommand
src/styles/        global.css: the palette, copied from internal/tui/styles/theme.go
public/            CNAME, robots.txt, icons, og.png
scripts/           make-og.mjs regenerates public/og.png
```

Adding a game to `internal/catalog` means adding it to the `games` list in
`src/pages/index.astro`, to the `games` command in
`src/components/LiveTerminal.astro` and to `scripts/og-template.html` too: the site is
static and cannot read the registry.

## Deploy

`.github/workflows/web.yml` lints, type-checks and builds on every pull request that
touches `web/`, and publishes `dist/` to GitHub Pages on a push to `main`. The custom
domain is `public/CNAME`.

Conventions and the reasons behind them are in [`CLAUDE.md`](./CLAUDE.md).
