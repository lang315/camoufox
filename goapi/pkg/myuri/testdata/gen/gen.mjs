// Records what @jwriter20/myuri's Actions ask of a host, for fixed seeds and
// inputs, into ../{mouse,scroll,frames,typing,key}.json. The Go port replays the same
// scenarios and must issue the same calls (myuri_test.go).
//
//   npm ci && node gen.mjs
//
// Regenerate the goldens whenever the pinned myuri version (package.json) changes,
// and run `node tables.mjs` too: the Go tables are copied from that version.
// It also writes ../../page_functions.json, the page functions the Go port
// runs in the page (pagefunctions.go embeds it).
//
// The host is a fake with a virtual clock: sleep(ms) and a click's hold advance
// it by exactly ms, so a run is deterministic and takes no real time. Each page
// target is a scripted sequence of scroll plans and hit-test answers, and each frame
// around one also of views, so a
// scenario needs no browser. `go test` reads the goldens; it never runs this.
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Actions, FRAME_VIEW_JS, HIT_TEST_JS, SCROLL_PLAN_JS, generateProfile, makeRng } from '@jwriter20/myuri';

const here = dirname(fileURLToPath(import.meta.url));
// Recorded in each golden, so a stale one is visible. The packages export no package.json.
const lock = JSON.parse(readFileSync(join(here, 'package-lock.json'), 'utf8')).packages;
const versions = {
    myuri: lock['node_modules/@jwriter20/myuri'].version,
    'cursory-js': lock['node_modules/cursory-js'].version,
};

const VIEWPORT = [1280, 720];
const CLOCK_START = 1000;

// A box as call values: its four numbers, or one null for none.
const box = (b) => (b ? [b.x, b.y, b.width, b.height] : [null]);

async function record(scenario) {
    const calls = [];
    let now = CLOCK_START;
    const cursors = {};
    const next = (list, key) => {
        const i = cursors[key] ?? 0;
        cursors[key] = i + 1;
        return list[Math.min(i, list.length - 1)];
    };
    const host = {
        async move(x, y) { calls.push(['move', x, y]); },
        async click(button, count, hold) { calls.push(['click', button, count, hold]); now += hold; },
        async down(button) { calls.push(['down', button]); },
        async up(button) { calls.push(['up', button]); },
        async wheel(dx, dy) { calls.push(['wheel', dx, dy]); },
        async keyDown(key) { calls.push(['keyDown', key]); },
        async keyUp(key) { calls.push(['keyUp', key]); },
        async insertText(text) { calls.push(['insertText', text]); },
        async viewport() { calls.push(['viewport']); return VIEWPORT; },
        now: () => now,
        async sleep(ms) { calls.push(['sleep', ms]); now += ms; },
        async offset(target) {
            calls.push(['offset', target.name]);
            return scenario.targets[target.name].offset;
        },
        async frames(target) {
            calls.push(['frames', target.name]);
            return (scenario.targets[target.name].frames ?? []).map((name) => ({ name }));
        },
        async evaluate(target, fn, arg) {
            const spec = scenario.targets[target.name];
            if (fn === SCROLL_PLAN_JS) {
                calls.push(['plan', target.name, arg.fromX, arg.fromY, arg.finishPosition, arg.pad, arg.edge,
                    ...box(arg.page), ...box(arg.clip), arg.still ?? false, ...box(arg.part)]);
                return structuredClone(next(spec.plans, `${target.name}:plan`));
            }
            if (fn === HIT_TEST_JS) {
                calls.push(['hit', target.name, arg.x, arg.y, arg.pressing]);
                return next(spec.hits, `${target.name}:hit`);
            }
            if (fn === FRAME_VIEW_JS) {
                calls.push(['view', target.name, ...box(arg)]);
                return structuredClone(next(spec.views, `${target.name}:view`));
            }
            throw new Error('unexpected page function');
        },
    };
    const actions = new Actions(host, makeRng(scenario.seed), { os: scenario.os, device: 'mouse', settings: scenario.settings });
    for (const op of scenario.ops) {
        try {
            if (op.op === 'move') await actions.move(op.x, op.y);
            else if (op.op === 'clickAt') await actions.clickAt(op.x, op.y, op.button, op.count);
            else if (op.op === 'press') await actions.press(op.button, op.count, op.modifiers);
            else if (op.op === 'wheel') await actions.wheel(op.dx, op.dy);
            else if (op.op === 'intoView') await actions.intoView({ name: op.target });
            else if (op.op === 'type') await actions.type(op.text);
            else if (op.op === 'key') await actions.key(op.key);
            else if (op.op === 'click') await actions.click({ name: op.target }, op.opts);
            else throw new Error(`unknown op ${op.op}`);
        } catch (e) {
            calls.push(['error', `${e.name}: ${e.message}`]);
        }
    }
    return { ...scenario, calls };
}

const rect = (x, y, width, height) => ({ x, y, width, height });
const plan = (over) => ({
    inView: true, deltaY: 0, hoverX: 640, hoverY: 360, isPage: true,
    region: rect(200, 300, 120, 40), box: rect(200, 300, 120, 40), borders: [1, 1],
    ...over,
});

// seed -> the OS its person is on, so every wheel style and move cadence is
// covered. The third value is the settings the Actions run with (undefined: myuri's).
const TUNED = {
    mouse: { speedFactor: 1.5 },
    overshoot: { radius: 80, threshold: 200, correctionSpeedFactor: 0.8, dwell: { minMs: 10, maxMs: 30 } },
    scroll: { speedFactor: 2, finishPosition: 0.3, realism: { speedIrregularity: 0.2 }, wheel: { pxPerNotch: 120, pxPerLine: 20 } },
};
const SEEDS = [[1, 'macos'], [7, 'windows'], [42, 'linux'], [12345, 'macos'], [4294967295, 'windows'], [99, 'linux', TUNED], [5, 'macos', TUNED]];

const mouseTargets = {
    // The first press misses (another element covers it); the retry reaches.
    covered: { offset: [0, 0], plans: [plan({})], hits: ['<div> intercepts pointer events', null] },
    ok: { offset: [0, 0], plans: [plan({ region: rect(600, 100, 200, 60), box: rect(590, 90, 220, 80) })], hits: [null] },
    // In a same-origin iframe: plans are in the frame's coordinates.
    framed: { offset: [30, 50], plans: [plan({ region: rect(40, 40, 90, 30), box: rect(30, 30, 110, 50) })], hits: [null] },
    gone: { offset: null, plans: [null], hits: [null] },
    offscreen: { offset: [0, 0], plans: [plan({ inView: false, region: null })], hits: [null] },
};

const mouseOps = [
    { op: 'move', x: 640, y: 360 },
    { op: 'move', x: 700, y: 400 },
    { op: 'move', x: 100, y: 650 },
    { op: 'move', x: 100, y: 650 },
    { op: 'move', x: 1200, y: 700 },
    { op: 'move', x: 1210, y: 705 },
    { op: 'clickAt', x: 300, y: 300, button: 'left', count: 1 },
    { op: 'clickAt', x: 302, y: 301, button: 'left', count: 2 },
    { op: 'press', button: 'left', count: 3 },
    { op: 'press', button: 'right', count: 1, modifiers: ['Shift', 'Control'] },
    { op: 'click', target: 'covered', opts: {} },
    { op: 'click', target: 'ok', opts: { button: 'middle', clickCount: 2 } },
    { op: 'click', target: 'ok', opts: { press: false } },
    { op: 'click', target: 'ok', opts: { position: { x: 12, y: 7 }, modifiers: ['Alt'] } },
    { op: 'click', target: 'framed', opts: {} },
    { op: 'click', target: 'covered', opts: { force: true } },
    { op: 'click', target: 'gone', opts: { attempts: 1 } },
    { op: 'click', target: 'offscreen', opts: { attempts: 2 } },
    { op: 'click', target: 'offscreen', opts: { timeout: 50 } },
];

// A target below the fold: not in view, the wheel runs, the element settles over
// two reads, and the next pass finds it in view.
const scrollTargets = {
    far: {
        offset: [0, 0],
        plans: [
            plan({ inView: false, deltaY: 900, region: null, box: rect(100, 1200, 300, 50) }),
            plan({ inView: false, deltaY: 0, box: rect(100, 640, 300, 50) }),
            plan({ inView: false, deltaY: 0, box: rect(100, 310, 300, 50) }),
            plan({ inView: false, deltaY: 0, box: rect(100, 310, 300, 50) }),
            plan({ inView: true, box: rect(100, 310, 300, 50), region: rect(100, 310, 300, 50) }),
        ],
        hits: [null],
    },
    // Scrolled up, inside an iframe, then clicked.
    back: {
        offset: [10, 20],
        plans: [
            plan({ inView: false, deltaY: -400, hoverX: 500, hoverY: 300, isPage: false, region: null, box: rect(50, -300, 200, 40) }),
            plan({ inView: false, deltaY: 0, box: rect(50, 100, 200, 40) }),
            plan({ inView: false, deltaY: 0, box: rect(50, 100, 200, 40) }),
            plan({ inView: true, box: rect(50, 200, 200, 40), region: rect(50, 200, 200, 40) }),
        ],
        hits: [null],
    },
    // A page that never stops moving: the landing wait gives up after its limit.
    drifting: {
        offset: [0, 0],
        plans: Array.from({ length: 80 }, (_, i) => plan({ inView: false, deltaY: i === 0 ? 300 : 0, region: null, box: rect(100, 900 - i * 7, 300, 50) })),
        hits: [null],
    },
    // Three scrolls, each measured four times. The first falls short and raises the wheel's scale. The other two
    // run into the scroller's limit: one reads a higher scale, which is not kept, and one a lower, which is.
    relearned: {
        offset: [0, 0],
        plans: [[1500, 300, 9000], ...Array(4).fill([1300, 200, 50]), ...Array(4).fill([1250, 100, 100]), [960, 50, 100]]
            .map(([y, deltaY, room]) => plan({ inView: false, deltaY, room, region: null, box: rect(100, y, 300, 50) })),
        hits: [null],
    },
    visible: { offset: [0, 0], plans: [plan({})], hits: [null] },
    gone: { offset: null, plans: [null], hits: [null] },
};

// Targets in frames that cut them off (the host's frames()). A frame's plans are
// for the part of the target it is asked to scroll to, in the window it is in.
const view = (b, clip, scrolls = true) => ({ box: b, clip, scrolls });
const still = { inView: false, deltaY: 0, region: null };
const frameTargets = {
    // A tall frame in a short scrolling box: the outer window scrolls it.
    boxed: {
        offset: [40, 40], frames: ['tall'],
        plans: [plan({ ...still, box: rect(20, 300, 200, 40) }), plan({ ...still, box: rect(20, 300, 200, 40) }), plan({ box: rect(20, 300, 200, 40), region: rect(20, 300, 200, 40) })],
        hits: [null],
    },
    tall: {
        views: [view(rect(40, 40, 280, 800), rect(40, 40, 280, 150)), view(rect(40, 40, 280, 800), rect(40, 40, 280, 150)), view(rect(40, -200, 280, 800), rect(40, 40, 280, 150))],
        plans: [plan({ ...still, deltaY: 240, hoverX: 180, hoverY: 110, isPage: false, room: 650 })],
        hits: [null],
    },
    // Two frames deep, scrolled by the outer frame's window. The first scroll runs into its limit, so it says nothing of the wheel's scale.
    nested: {
        offset: [60, 70], frames: ['inner', 'outer'],
        plans: [plan({ ...still, box: rect(10, 900, 100, 30) }), plan({ ...still, box: rect(10, 700, 100, 30) })],
        hits: [null],
    },
    inner: {
        views: [view(rect(20, 30, 280, 1000), rect(20, 30, 280, 100))],
        plans: [plan({ ...still, deltaY: 700, hoverX: 100, hoverY: 60, room: 200 }), plan({ ...still, deltaY: 500, hoverX: 100, hoverY: 60, room: 800 })],
        hits: [null],
    },
    outer: { views: [view(rect(40, 40, 300, 150), rect(40, 40, 300, 150), false)], plans: [plan({ ...still })], hits: [null] },
    // Past the end of a frame that no wheel scrolls: the page around it is not scrolled for it, and the click says why.
    cut: { offset: [40, 40], frames: ['stuck'], plans: [plan({ ...still, box: rect(20, 900, 200, 40) })], hits: [null] },
    stuck: { views: [view(rect(40, 40, 280, 400), rect(40, 40, 280, 400), false)], plans: [plan({ ...still, deltaY: 300 })], hits: [null] },
    // The columns the frame shows leave the target out: nothing is scrolled, and the click says why.
    sideways: { offset: [40, 40], frames: ['slim'], plans: [plan({ ...still, deltaY: 500, box: rect(400, 10, 100, 30) })], hits: [null] },
    slim: { views: [view(rect(40, 40, 600, 400), rect(40, 40, 200, 400))], plans: [plan({})], hits: [null] },
    // What covers the frame takes the first press; the second attempt reaches.
    covered: { offset: [40, 40], frames: ['under'], plans: [plan({})], hits: [null] },
    under: { views: [view(rect(40, 40, 600, 600), rect(40, 40, 600, 600))], plans: [plan({})], hits: ['<div> intercepts pointer events', null] },
};
const frameOps = [
    { op: 'click', target: 'boxed', opts: {} },
    { op: 'intoView', target: 'nested' },
    { op: 'click', target: 'nested', opts: { attempts: 1 } },
    { op: 'click', target: 'cut', opts: { attempts: 1 } },
    { op: 'click', target: 'sideways', opts: { attempts: 1 } },
    { op: 'click', target: 'covered', opts: {} },
];

const scrollOps = [
    { op: 'wheel', dx: 0, dy: 700 },
    { op: 'wheel', dx: 0, dy: -250 },
    { op: 'wheel', dx: 0, dy: 60 },
    { op: 'wheel', dx: 0, dy: 3 },
    { op: 'wheel', dx: 300, dy: 0 },
    { op: 'wheel', dx: -200, dy: 400 },
    { op: 'wheel', dx: 0, dy: 0 },
    { op: 'wheel', dx: 0, dy: 2400 },
    { op: 'intoView', target: 'visible' },
    { op: 'intoView', target: 'gone' },
    { op: 'intoView', target: 'far' },
    { op: 'click', target: 'back', opts: {} },
    { op: 'intoView', target: 'drifting' },
    { op: 'intoView', target: 'relearned' },
    { op: 'wheel', dx: 0, dy: 700 },
];

async function write(file, targets, ops, seeds = SEEDS) {
    const cases = [];
    for (const [seed, os, settings] of seeds) {
        cases.push(await record({ name: `${file}-${seed}-${os}`, seed, os, settings, targets, ops }));
    }
    writeFileSync(join(here, '..', `${file}.json`), `${JSON.stringify({ versions, viewport: VIEWPORT, clockStart: CLOCK_START, cases })}\n`);
}

writeFileSync(join(here, '..', '..', 'page_functions.json'), `${JSON.stringify({ SCROLL_PLAN_JS: SCROLL_PLAN_JS.toString(), HIT_TEST_JS: HIT_TEST_JS.toString(), FRAME_VIEW_JS: FRAME_VIEW_JS.toString() }, null, 1)}\n`);

await write('mouse', mouseTargets, mouseOps);
await write('scroll', scrollTargets, scrollOps);
await write('frames', frameTargets, frameOps);

// Typing and keys: a capital and punctuation, non-ASCII (accents the typer may
// mistype, CJK and an emoji it types literally), and a long text with a newline
// and digits. One stream per case, so each text starts where the last left off.
// The third value is the settings (undefined: myuri's, 80 wpm).
const KEY_SEEDS = [
    [1, 'macos', undefined],
    [42, 'linux', { typing: { wpm: 55 } }],
    [4294967295, 'windows', { typing: { wpm: 120 } }],
    [3, 'linux', { typing: { mistakeMultiplier: 3, pauses: { rate: 2, length: 2 } } }],
];
const typingOps = [
    { op: 'type', text: 'Hello, World.' },
    { op: 'type', text: 'café naïve ÉCOLE 日本語 😀' },
    { op: 'type', text: 'The quick brown fox jumps over 13 lazy dogs;\nthey zigzag, quickly!' },
    // İ lowercases to two UTF-16 units in JS, so İstanbul is a nine-letter, complex word.
    { op: 'type', text: 'İstanbul '.repeat(60).trim() },
];
const keyOps = ['Enter', 'Tab', 'Control+a', 'Meta+Shift+z', 'A', '?', 'Control++', '+', 'Backspace'].map((key) => ({ op: 'key', key }));

await write('typing', {}, typingOps, KEY_SEEDS);
await write('key', {}, keyOps, KEY_SEEDS);

// The person a seed draws around settings (profile.ts), for the Go port's
// profile function: each case is (seed, settings, os) and the settings it draws.
// The settings name the mouse, as the launchers' glue does: the port has no trackpad.
const PROFILES = [
    [1, undefined, 'macos'],
    [42, undefined, 'linux'],
    [4294967295, { variation: 0 }, 'windows'],
    [7, { variation: 0.5, typing: { wpm: 60, pauses: { rate: 2, length: 0.5 } }, scroll: { device: 'mouse' } }, 'windows'],
    [12345, { mouse: { speedFactor: 2 }, scroll: { wheel: { style: 'notched' } } }, 'macos'],
];
writeFileSync(join(here, '..', 'profile.json'), `${JSON.stringify({
    versions,
    cases: PROFILES.map(([seed, settings, os]) => {
        const named = { ...settings, scroll: { device: 'mouse', ...settings?.scroll } };
        return { seed, settings: named, os, profile: generateProfile(seed, named, os) };
    }),
})}\n`);
