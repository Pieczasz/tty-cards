const EASE_OUT = "cubic-bezier(0.23, 1, 0.32, 1)";

const RISE_PX = 10;
const MS_RISE = 520;

const DEAL_FROM = "translate(-12px, -6px)";
const DEAL_TILT_DEG = -6;
const MS_DEAL = 380;
const MS_DEAL_STAGGER = [0, 55, 95, 125, 150];
const MS_BETWEEN_FANS = 90;

const MS_KEYSTROKE_MIN = 45;
const MS_KEYSTROKE_SPREAD = 70;
const MS_AFTER_SPACE = 110;
const MS_BEFORE_DOT = 70;
const MS_BEFORE_TYPING = 450;
const MS_BEAT_AFTER_TYPING = 520;

const MS_UNTIL_EVERYTHING_IS_SHOWN = 5000;

const prefersReducedMotion = matchMedia(
  "(prefers-reduced-motion: reduce)",
).matches;

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function isVisibleAtFirstPaint(el: Element) {
  const box = el.getBoundingClientRect();
  return box.top < innerHeight * 0.9 && box.bottom > 0;
}

function onFirstSight(
  els: Element[],
  run: (el: Element, orderInBatch: number) => void,
  visibleFraction: number,
) {
  const observer = new IntersectionObserver(
    (entries) => {
      const seen = entries.filter((entry) => entry.isIntersecting);
      seen.forEach((entry, order) => {
        observer.unobserve(entry.target);
        run(entry.target, order);
      });
    },
    { threshold: visibleFraction },
  );
  for (const el of els) observer.observe(el);
}

function keystrokeDelay(ch: string, next: string | undefined) {
  const humanSpread =
    ((Math.random() + Math.random()) / 2) * MS_KEYSTROKE_SPREAD;
  return (
    MS_KEYSTROKE_MIN +
    humanSpread +
    (ch === " " ? MS_AFTER_SPACE : 0) +
    (next === "." ? MS_BEFORE_DOT : 0)
  );
}

async function typeCommand(target: HTMLElement, text: string) {
  const commandLine = target.closest("[data-ssh]");
  commandLine?.setAttribute("data-typing", "");

  target.textContent = "";
  await sleep(MS_BEFORE_TYPING);

  const chars = [...text];
  for (const [i, ch] of chars.entries()) {
    target.textContent += ch;
    await sleep(keystrokeDelay(ch, chars[i + 1]));
  }

  await sleep(MS_BEAT_AFTER_TYPING);
  commandLine?.removeAttribute("data-typing");
}

function hide(el: HTMLElement) {
  el.style.opacity = "0";
}

function unhide(el: HTMLElement) {
  el.style.removeProperty("opacity");
}

function startTypewriters() {
  for (const el of document.querySelectorAll<HTMLElement>(
    "[data-typewriter]",
  )) {
    typeCommand(el, el.dataset.typewriter || "");
  }
}

function rise(el: HTMLElement) {
  el.animate(
    [
      { opacity: 0, transform: `translateY(${RISE_PX}px)` },
      { opacity: 1, transform: "none" },
    ],
    { duration: MS_RISE, easing: EASE_OUT, fill: "backwards" },
  );
  unhide(el);
}

function dealIn(card: HTMLElement, index: number, fanDelay: number) {
  const restingAngle = Number(card.dataset.rot ?? 0);
  card.animate(
    [
      {
        opacity: 0,
        transform: `${DEAL_FROM} rotate(${restingAngle + DEAL_TILT_DEG}deg)`,
      },
      { opacity: 1, transform: `rotate(${restingAngle}deg)` },
    ],
    {
      duration: MS_DEAL,
      delay: fanDelay + (MS_DEAL_STAGGER[index] ?? 0),
      easing: EASE_OUT,
      fill: "backwards",
    },
  );
  unhide(card);
}

function stageSectionsBelowTheFold(): HTMLElement[] {
  const hidden = [
    ...document.querySelectorAll<HTMLElement>("[data-rise]"),
  ].filter((el) => !isVisibleAtFirstPaint(el));
  for (const el of hidden) hide(el);
  onFirstSight(hidden, (el) => rise(el as HTMLElement), 0.15);
  return hidden;
}

function cardsOf(fan: Element) {
  return [...fan.children] as HTMLElement[];
}

function stageHandsBelowTheFold(): HTMLElement[] {
  const fans = [
    ...document.querySelectorAll<HTMLElement>("[data-deal]"),
  ].filter((fan) => !isVisibleAtFirstPaint(fan));
  const cards = fans.flatMap(cardsOf);
  for (const card of cards) hide(card);
  onFirstSight(
    fans,
    (fan, order) => {
      for (const [i, card] of cardsOf(fan).entries()) {
        dealIn(card, i, order * MS_BETWEEN_FANS);
      }
    },
    0.4,
  );
  return cards;
}

function showWhateverIsStillHidden(staged: HTMLElement[]) {
  for (const el of staged) {
    if (el.style.opacity === "0") unhide(el);
  }
}

function choreograph() {
  startTypewriters();
  const staged = [...stageSectionsBelowTheFold(), ...stageHandsBelowTheFold()];
  setTimeout(
    () => showWhateverIsStillHidden(staged),
    MS_UNTIL_EVERYTHING_IS_SHOWN,
  );
}

if (!prefersReducedMotion) choreograph();
