/// <reference types="vite/client" />
// 作成画面。部品の内部には触れず、DOM と偽の YT.Player だけで確かめる。
import { afterEach, beforeEach, describe, expect, test, vi, type Mock } from 'vitest';
import template from '../templates/new.html?raw';

const A = 'aaaaaaaaaaa';
const B = 'bbbbbbbbbbb';
const C = 'ccccccccccc';
const url = (id: string) => `https://www.youtube.com/watch?v=${id}`;

const PlayerState = { UNSTARTED: -1, ENDED: 0, PLAYING: 1, PAUSED: 2, BUFFERING: 3, CUED: 5 };

type Options = {
  host?: string;
  videoId: string;
  playerVars?: Record<string, unknown>;
  events?: { onReady?: (e: unknown) => void; onStateChange?: (e: unknown) => void };
};
type Range = { videoId: string; startSeconds: number; endSeconds: number };

let players: FakePlayer[];

// 本物の YT.Player は、準備が終わるまで loadVideoById などのメソッドを持たない。
class FakePlayer {
  options: Options;
  videoId: string; // いま表示している動画
  time = 0;
  duration = 0;
  state = PlayerState.UNSTARTED;
  declare loadVideoById: Mock;
  declare playVideo: Mock;
  declare pauseVideo: Mock;
  declare seekTo: Mock;
  declare getCurrentTime: () => number;
  declare getPlayerState: () => number;
  declare getDuration: () => number;

  constructor(target: string | HTMLElement, options: Options) {
    const el = typeof target === 'string' ? document.getElementById(target) : target;
    if (!el) throw new Error('player target not found');
    const frame = document.createElement('iframe');
    frame.id = el.id;
    el.replaceWith(frame);
    this.options = options;
    this.videoId = options.videoId;
    players.push(this);
  }

  ready() {
    this.loadVideoById = vi.fn((v: string | Range) => {
      this.videoId = typeof v === 'string' ? v : v.videoId;
    });
    this.playVideo = vi.fn();
    this.pauseVideo = vi.fn();
    this.seekTo = vi.fn();
    this.getCurrentTime = () => this.time;
    this.getPlayerState = () => this.state;
    this.getDuration = () => this.duration;
    this.options.events?.onReady?.({ target: this });
  }

  change(state: number) {
    this.state = state;
    this.options.events?.onStateChange?.({ target: this, data: state });
  }
}

const api = window as unknown as { onYouTubeIframeAPIReady?: () => void };

let svelte: typeof import('svelte');
let app: Record<string, unknown> | undefined;
let pageErrors: unknown[];
const onError = (e: ErrorEvent) => {
  pageErrors.push(e.error ?? e.message);
  e.preventDefault();
};

async function settle() {
  for (let i = 0; i < 3; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await svelte.tick();
  }
}

// ページを開き直した状態にする（history は残す）
async function newPage() {
  if (app) await svelte.unmount(app);
  app = undefined;
  vi.unstubAllGlobals();
  vi.resetModules();
  delete api.onYouTubeIframeAPIReady;
  players = [];
  document.head.innerHTML = '';
  document.body.innerHTML = '';
  svelte = await import('svelte');
}

type Props = { url: string; start: string; end: string; title: string };
const empty: Props = { url: '', start: '', end: '', title: '' };

async function render(props: Partial<Props> = {}) {
  const { default: NewClip } = await import('./NewClip.svelte');
  app = svelte.mount(NewClip, { target: document.body, props: { ...empty, ...props } });
  svelte.flushSync();
  await settle();
}

async function apiReady() {
  vi.stubGlobal('YT', { Player: FakePlayer, PlayerState });
  expect(api.onYouTubeIframeAPIReady, 'window.onYouTubeIframeAPIReady').toBeTypeOf('function');
  api.onYouTubeIframeAPIReady!();
  await settle();
}

function $<T extends HTMLElement = HTMLElement>(id: string): T {
  const el = document.getElementById(id);
  if (!el) throw new Error(`#${id} not found`);
  return el as T;
}
const field = (name: keyof Props) => {
  const el = document.querySelector<HTMLInputElement>(`#clip-form input[name="${name}"]`);
  if (!el) throw new Error(`input[name=${name}] not found`);
  return el;
};
const values = () => ({
  url: field('url').value,
  start: field('start').value,
  end: field('end').value,
  title: field('title').value,
});
const times = () => [field('start').value, field('end').value];
const thumbs = () => [$<HTMLInputElement>('start-slider').value, $<HTMLInputElement>('end-slider').value];
const ends = () => [$('view-min').textContent?.trim(), $('view-max').textContent?.trim()];
const disabled = () => [$<HTMLInputElement>('start-slider').disabled, $<HTMLInputElement>('end-slider').disabled];
const length = () => ($('length').textContent ?? '').replace(/\s+/g, ' ').trim();
const cssVar = (name: string) => Number($('slider').style.getPropertyValue(name));

// 部品を hidden で隠しても、そもそも描かなくても、見えないことに変わりはない
const shown = (el: Element | null | undefined) => !!el && !el.closest('[hidden]');
const buttons = (label: string) =>
  [...document.querySelectorAll('button')].filter((b) => b.textContent?.trim() === label);
const playerButtons = [
  ['back5', '5秒戻す'],
  ['play', '再生 / 一時停止'],
  ['forward5', '5秒進む'],
  ['set-start', '再生位置を開始にする'],
  ['set-end', '再生位置を終了にする'],
  ['preview', 'この範囲をプレビュー'],
] as const;
const playerParts = () => [
  document.getElementById('player-wrap'),
  document.getElementById('start-slider'),
  document.getElementById('end-slider'),
  ...playerButtons.map(([id]) => document.getElementById(id)),
];

function send(el: HTMLElement, type: string) {
  el.dispatchEvent(new Event(type, { bubbles: true }));
}
async function input(el: HTMLInputElement, value: string) {
  el.value = value;
  send(el, 'input');
  await settle();
}
// ブラウザで欄を書き換えて確定したときと同じく input → change の順
async function enter(name: keyof Props, value: string) {
  await input(field(name), value);
  send(field(name), 'change');
  await settle();
}
const drag = (id: 'start-slider' | 'end-slider', value: number) => input($<HTMLInputElement>(id), String(value));
async function release(id: 'start-slider' | 'end-slider') {
  send($(id), 'change');
  await settle();
}
async function click(id: string) {
  $(id).click();
  await settle();
}

const player = () => players[players.length - 1];
async function playerReady() {
  player().ready();
  await settle();
}
async function duration(seconds: number) {
  player().duration = seconds;
  player().change(PlayerState.PLAYING);
  await settle();
}

// 動画を読み込んで、プレーヤーの準備まで終えた状態
async function loaded(props: Partial<Props> = {}) {
  await render(props);
  await apiReady();
  if (!props.url) await input(field('url'), url(A));
  expect(players, 'YT.Player').toHaveLength(1);
  await playerReady();
}

beforeEach(async () => {
  history.replaceState(null, '');
  pageErrors = [];
  window.addEventListener('error', onError);
  await newPage();
});

afterEach(async () => {
  if (app) await svelte.unmount(app);
  app = undefined;
  window.removeEventListener('error', onError);
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  expect(pageErrors, '画面で例外が出た').toEqual([]);
});

describe('フォームの形', () => {
  test('今と同じ送信先・ラベル・name・id の入力欄がある', async () => {
    await render();
    const form = $<HTMLFormElement>('clip-form');
    expect(form.getAttribute('method')).toBe('post');
    expect(form.getAttribute('action')).toBe('/clips');

    const control = (label: string) => {
      const l = [...form.querySelectorAll('label')].find((e) => e.textContent?.trim().startsWith(label));
      expect(l, `label ${label}`).toBeDefined();
      return l!.control as HTMLInputElement;
    };
    const u = control('YouTubeのURL');
    expect([u.id, u.name, u.type, u.required]).toEqual(['url', 'url', 'text', true]);
    expect(u.placeholder).toBe('https://www.youtube.com/watch?v=...');
    for (const [name, label] of [['start', '開始時間'], ['end', '終了時間']]) {
      const c = control(label);
      expect([c.id, c.name, c.type, c.required]).toEqual([name, name, 'text', true]);
      expect([c.getAttribute('autocomplete'), c.getAttribute('inputmode'), c.placeholder]).toEqual(['off', null, '0:00']);
    }
    const t = control('クリップのタイトル');
    expect([t.name, t.type, t.maxLength, t.required]).toEqual(['title', 'text', 100, true]);
  });

  test('ボタン・案内・クラス・aria-live が今と同じ', async () => {
    await loaded();
    for (const [id, label] of playerButtons) {
      expect(buttons(label), label).toHaveLength(1);
      expect(buttons(label)[0].id).toBe(id);
      expect(buttons(label)[0].type).toBe('button');
    }
    const submit = buttons('クリップを作成してリンクを発行');
    expect(submit).toHaveLength(1);
    expect(submit[0].type).toBe('submit');
    expect(submit[0].classList.contains('button') && submit[0].classList.contains('submit')).toBe(true);
    expect([...document.querySelectorAll('button')].filter((b) => b.type === 'submit')).toHaveLength(1);
    expect(document.body.textContent).not.toContain('読み込む');

    for (const sel of ['.controls #play', '.slider#slider #start-slider', '.slider#slider #end-slider',
      '.range-ends #view-min', '.range-ends #view-max', '.times #start', '.times #end',
      '.times #set-start', '.times #set-end', '#player-wrap iframe']) {
      expect(document.querySelector(sel), sel).not.toBeNull();
    }
    expect(document.querySelector('.hint')?.textContent?.trim()).toBe(
      '長さは1〜60秒です。時間は 1:21:32 のように入力します（秒だけでも入力できます）。');
    expect($('length').getAttribute('aria-live')).toBe('polite');

    for (const [id, label] of [['start-slider', '開始'], ['end-slider', '終了']]) {
      const sl = $<HTMLInputElement>(id);
      expect(sl.type).toBe('range');
      expect(sl.step).toBe('1');
      expect(sl.hasAttribute('name')).toBe(false);
      expect(sl.getAttribute('aria-label')).toBe(label);
    }
  });

  test('送信は普通のフォーム送信で、4 つの値がそのまま送られる', async () => {
    await loaded();
    await enter('title', 'ほげ');
    expect(Object.fromEntries(new FormData($<HTMLFormElement>('clip-form')))).toEqual({
      url: url(A), start: '0:00', end: '0:30', title: 'ほげ',
    });
    const e = new Event('submit', { bubbles: true, cancelable: true });
    $('clip-form').dispatchEvent(e);
    expect(e.defaultPrevented).toBe(false);
  });

  test('サーバーから渡された値が、そのままの文字として入る', async () => {
    const props = { url: 'https://youtu.be/x?a="<b>&amp;', start: '40', end: '10', title: ' <script>"\'</script> &lt; ' };
    await render(props);
    expect(values()).toEqual(props);
    expect(document.querySelector('#clip-form script')).toBeNull();
  });

  // テンプレートが値を置く属性と new.ts が読む属性が食い違うと、値が黙って消える
  test('new.ts は #new-clip の data-* の値を入力欄に入れる', async () => {
    const tag = template.match(/<div\b[^>]*\bid="new-clip"[^>]*>/)?.[0];
    expect(tag, 'new.html の <div id="new-clip">').toBeDefined();
    const want = { URL: 'https://youtu.be/x?a="<', Start: '12', End: '34', Title: '<"題">' };
    const target = document.createElement('div');
    target.id = 'new-clip';
    const attrs = [...tag!.matchAll(/(data-[\w-]+)="\{\{[^}]*\.Page\.Form\.(\w+)[^}]*\}\}"/g)];
    expect(attrs.map((m) => m[2]).sort()).toEqual(['End', 'Start', 'Title', 'URL']);
    for (const [, attr, key] of attrs) target.setAttribute(attr, want[key as keyof typeof want]);
    document.body.appendChild(target);
    await import('./new');
    await settle();
    expect(values()).toEqual({ url: want.URL, start: want.Start, end: want.End, title: want.Title });
  });
});

describe('動画の読み込み', () => {
  test('開いただけでは、プレーヤーの部品も長さの文も出ない', async () => {
    await render();
    expect(document.querySelector('script[src="https://www.youtube.com/iframe_api"]')).not.toBeNull();
    for (const el of playerParts()) expect(shown(el), el?.id).toBe(false);
    expect(times()).toEqual(['', '']);
    expect(length()).toBe('');
    await apiReady();
    expect(players).toHaveLength(0);
    for (const el of playerParts()) expect(shown(el), el?.id).toBe(false);
    expect(length()).toBe('');
  });

  test('URL を入れると読み込み、部品が出て、0:00 と 0:30 が入る', async () => {
    await render();
    await apiReady();
    await input(field('url'), url(A));
    expect(players).toHaveLength(1);
    expect(player().options).toMatchObject({
      host: 'https://www.youtube-nocookie.com', videoId: A, playerVars: { rel: 0, playsinline: 1 },
    });
    for (const el of playerParts()) expect(shown(el), el?.id).toBe(true);
    expect(times()).toEqual(['0:00', '0:30']);
    expect(thumbs()).toEqual(['0', '30']);
    expect(ends()).toEqual(['0:00', '2:00']);
    expect(length()).toBe('切り抜きの長さ: 30秒');
    expect($('length').querySelector('.seconds')?.textContent).toBe('30秒');
    expect($('length').querySelector('.error')).toBeNull();
  });

  test('打ってから消した空欄にも、0 と 30 が入る', async () => {
    await render();
    await apiReady();
    await enter('start', '5');
    await enter('end', '9');
    await enter('start', '');
    await enter('end', '');
    await enter('url', url(A));
    expect(times()).toEqual(['0:00', '0:30']);
  });

  test('空白だけの欄は空とみなし、0:00 と 0:30 が入る', async () => {
    await render({ start: '  ', end: '　' });
    expect(length()).toBe('');
    await apiReady();
    await input(field('url'), url(A));
    expect(times()).toEqual(['0:00', '0:30']);
  });

  test.each([['abc', '1:99'], ['', '1:99'], ['1:5', '']])(
    '読めない値は空とみなさず、開始 %j・終了 %j は動画を読み込んでも変わらない', async (start, end) => {
      // 打ってから読み込む場合
      await render();
      await apiReady();
      await enter('start', start);
      await enter('end', end);
      await enter('url', url(A));
      await playerReady();
      await duration(15);
      expect(times()).toEqual([start, end]);
      // サーバーから戻ってきた値の場合
      await newPage();
      history.replaceState(null, '');
      await loaded({ url: url(A), start, end });
      await duration(15);
      expect(times()).toEqual([start, end]);
    });

  test('URL でない文字では読み込まない', async () => {
    await render();
    await apiReady();
    await input(field('url'), 'https://example.com/watch?v=' + A);
    expect(players).toHaveLength(0);
    for (const el of playerParts()) expect(shown(el), el?.id).toBe(false);
  });

  test('渡された URL は API の準備ができたら読み込み、値は変えない', async () => {
    const props = { url: url(A), start: '100', end: '130', title: 't' };
    await render(props);
    expect(players).toHaveLength(0);
    await apiReady();
    expect(players.map((p) => p.videoId)).toEqual([A]);
    await playerReady();
    await duration(600);
    expect(values()).toEqual(props);
  });

  test.each([['5', ''], ['', '40']])('開始 %j・終了 %j のように片方でも入っていれば、0 と 30 を入れない', async (start, end) => {
    await loaded({ url: url(A), start, end });
    await duration(600);
    expect(times()).toEqual([start, end]);
  });

  test('別の動画に替えると同じプレーヤーで読み直し、同じ動画や不正な URL では読み直さない', async () => {
    await loaded();
    await enter('start', '10');
    await enter('end', '50');
    await input(field('url'), `https://youtu.be/${A}`);
    await input(field('url'), 'https://youtu.be/');
    expect(player().loadVideoById).not.toHaveBeenCalled();
    await input(field('url'), url(B));
    expect(players).toHaveLength(1);
    expect(player().loadVideoById).toHaveBeenCalledTimes(1);
    expect(player().videoId).toBe(B);
    expect(times()).toEqual(['0:10', '0:50']);
  });
});

describe('準備が終わる前に URL を替える (#54)', () => {
  test.each([
    [[A, B]],
    [[A, B, C]],
    [[A, B, A]],
  ])('%j: 例外にならず、最後の動画になる', async (ids) => {
    await render();
    await apiReady();
    for (const id of ids) await input(field('url'), url(id));
    expect(pageErrors).toEqual([]);
    await playerReady();
    expect(player().videoId).toBe(ids[ids.length - 1]);
    expect(document.querySelectorAll('#player-wrap iframe')).toHaveLength(1);
  });

  test('API の読み込み前に替えても、最後の動画になる', async () => {
    await render();
    await input(field('url'), url(A));
    await input(field('url'), url(B));
    await apiReady();
    await playerReady();
    expect(player().videoId).toBe(B);
  });

  test('準備の前にボタンを押しても例外にならない', async () => {
    await render();
    await apiReady();
    await input(field('url'), url(A));
    for (const [id] of playerButtons) await click(id);
    expect(pageErrors).toEqual([]);
    expect(times()).toEqual(['0:00', '0:30']);
  });
});

describe('入力欄とスライダーの連動', () => {
  test('入力欄を変えると、つまみ・読み上げ・塗り・両端の時刻が合う', async () => {
    await loaded();
    await enter('start', '1:20');
    await enter('end', '1:50');
    expect(thumbs()).toEqual(['80', '110']);
    expect($('start-slider').getAttribute('aria-valuetext')).toBe('1:20');
    expect($('end-slider').getAttribute('aria-valuetext')).toBe('1:50');
    expect(ends()).toEqual(['0:00', '2:00']);
    expect(cssVar('--from')).toBeCloseTo(80 / 120);
    expect(cssVar('--to')).toBeCloseTo(110 / 120);
    expect(length()).toBe('切り抜きの長さ: 30秒');
  });

  test('1 時間より後ろへ移り、また戻っても、つまみの value が合う', async () => {
    await loaded();
    await enter('start', '3600');
    await enter('end', '3630');
    expect(ends()).toEqual(['59:15', '1:01:15']);
    expect(thumbs()).toEqual(['3600', '3630']);
    expect([$<HTMLInputElement>('start-slider').min, $<HTMLInputElement>('end-slider').max]).toEqual(['3555', '3675']);
    await enter('start', '10');
    await enter('end', '40');
    expect(ends()).toEqual(['0:00', '2:00']);
    expect(thumbs()).toEqual(['10', '40']);
  });

  test('開始のつまみは、表示範囲の中央より右にあるときだけ前面にする', async () => {
    await loaded();
    expect($('start-slider').classList.contains('front')).toBe(false);
    await enter('end', '100');
    await enter('start', '61');
    expect($('start-slider').classList.contains('front')).toBe(true);
    await enter('start', '60');
    expect($('start-slider').classList.contains('front')).toBe(false);
  });

  test('1 時間より後ろの表記でも、つまみと読み上げが合う', async () => {
    await loaded();
    await enter('start', '1:21:32');
    await enter('end', '1:22:02');
    expect(thumbs()).toEqual(['4892', '4922']);
    expect($('start-slider').getAttribute('aria-valuetext')).toBe('1:21:32');
    expect($('end-slider').getAttribute('aria-valuetext')).toBe('1:22:02');
    expect(length()).toBe('切り抜きの長さ: 30秒');
    await drag('end-slider', 4930);
    expect(times()).toEqual(['1:21:32', '1:22:10']);
  });

  test('つまみを動かすと入力欄に入る', async () => {
    await loaded();
    await drag('end-slider', 45);
    expect(times()).toEqual(['0:00', '0:45']);
    await drag('start-slider', 20);
    expect(times()).toEqual(['0:20', '0:45']);
    expect(length()).toBe('切り抜きの長さ: 25秒');
    expect(cssVar('--from')).toBeCloseTo(20 / 120);
    expect($('start-slider').getAttribute('aria-valuetext')).toBe('0:20');
  });

  test('終了のつまみは 60 秒で止まり、動かし続けても先へ行かない', async () => {
    await loaded();
    for (const v of [80, 100, 120]) {
      await drag('end-slider', v);
      expect(times()).toEqual(['0:00', '1:00']);
      expect(thumbs()).toEqual(['0', '60']);
    }
  });

  test('開始のつまみは 60 秒で止まり、動かし続けても先へ行かない', async () => {
    await loaded();
    await enter('end', '130');
    await enter('start', '100');
    for (const v of [68, 62, 56]) {
      await drag('start-slider', v);
      expect(times()).toEqual(['1:10', '2:10']);
      expect(thumbs()).toEqual(['70', '130']);
    }
  });

  test('つまみは 1 秒で止まり、もう片方は動かない', async () => {
    await loaded();
    for (const v of [30, 40]) {
      await drag('start-slider', v);
      expect(times()).toEqual(['0:29', '0:30']);
      expect(thumbs()).toEqual(['29', '30']);
    }
    await enter('start', '10');
    for (const v of [5, 0]) {
      await drag('end-slider', v);
      expect(times()).toEqual(['0:10', '0:11']);
      expect(thumbs()).toEqual(['10', '11']);
    }
  });

  test('表示範囲は、動かしている間は変えず、つまみを離したときに取り直す', async () => {
    await loaded();
    await enter('end', '110');
    await enter('start', '90');
    expect(ends()).toEqual(['0:00', '2:00']);
    await drag('end-slider', 120); // 右端に触れる
    expect(ends()).toEqual(['0:00', '2:00']);
    await release('end-slider');
    expect(ends()).toEqual(['0:45', '2:45']);
    expect(thumbs()).toEqual(['90', '120']);
    expect(times()).toEqual(['1:30', '2:00']);
  });
});

describe('入力した時間の表記', () => {
  const forms: [string, string][] = [
    ['4892', '1:21:32'],
    ['81:32', '1:21:32'],
    ['1:21:32', '1:21:32'],
    ['01:02:03', '1:02:03'],
    ['45', '0:45'],
    ['040', '0:40'],
    ['80', '1:20'],
    ['１：２０', '1:20'],
    ['４８９２', '1:21:32'],
    [' 1:20 ', '1:20'],
  ];

  test.each(forms)('%j は、打っている間は書き換えず、欄を離れると %s に直る', async (typed, want) => {
    await render();
    for (const name of ['start', 'end'] as const) {
      await input(field(name), typed);
      expect(field(name).value).toBe(typed);
      send(field(name), 'change');
      await settle();
      expect(field(name).value).toBe(want);
      expect(new FormData($<HTMLFormElement>('clip-form')).get(name)).toBe(want);
    }
  });

  test('打っている途中の読める値は、書き換えずにスライダーへ写す', async () => {
    await loaded();
    await input(field('end'), '１：００');
    expect(field('end').value).toBe('１：００');
    expect(thumbs()).toEqual(['0', '60']);
    await input(field('start'), '45');
    expect(field('start').value).toBe('45');
    expect(thumbs()).toEqual(['45', '60']);
  });
});

describe('正しくない区間', () => {
  const EMPTY = '切り抜きの長さ: -（開始と終了を入力してください）';
  const UNREADABLE = '切り抜きの長さ: -（開始と終了は 1:21:32 の形で入力してください）';
  const TYPING = '切り抜きの長さ: -';
  const out = (n: number) => `切り抜きの長さ: ${n}秒（1〜60秒にしてください）`;
  const error = () => $('length').querySelector('.error');
  // スライダーに出ているもの全部。読めない間に NaN が入らないことを見る
  const slider = () => ({
    thumbs: thumbs(),
    ends: ends(),
    css: [cssVar('--from'), cssVar('--to')],
    text: [$('start-slider').getAttribute('aria-valuetext'), $('end-slider').getAttribute('aria-valuetext')],
  });

  // 100〜130 秒の正しい区間にした状態
  async function valid() {
    await loaded();
    await enter('end', '2:10');
    await enter('start', '1:40');
    expect(disabled()).toEqual([false, false]);
    return slider();
  }

  test.each<['start' | 'end', string, string]>([
    ['start', '', EMPTY],
    ['end', '', EMPTY],
    ['start', '1:99', UNREADABLE],
    ['start', '1:5', UNREADABLE],
    ['start', 'abc', UNREADABLE],
    ['start', '-1', UNREADABLE],
    ['start', '１：９９', UNREADABLE],
    ['end', '130.5', UNREADABLE],
    ['end', '1:60:00', UNREADABLE],
    ['end', '100000', UNREADABLE],
    ['end', '2:41', out(61)],
    ['end', '1:40', out(0)],
    ['end', '1:30', out(-10)],
  ])('%s=%j: 理由が出てスライダーは止まり、位置と両端は変わらない', async (name, value, want) => {
    const before = await valid();

    await enter(name, value);
    expect(length()).toBe(want);
    expect(error()).not.toBeNull();
    expect(disabled()).toEqual([true, true]);
    expect(slider()).toEqual(before);
    expect(field(name).value).toBe(value);

    await enter(name, name === 'start' ? '1:50' : '2:20');
    expect(disabled()).toEqual([false, false]);
    expect(thumbs()).toEqual(name === 'start' ? ['110', '130'] : ['100', '140']);
    expect(error()).toBeNull();
  });

  test.each<'start' | 'end'>(['start', 'end'])(
    '%s を打っている途中の読めない値には理由を出さず、スライダーは止めたまま動かさない', async (name) => {
      const before = await valid();
      for (const partial of [':', '1:', '1:2', '1:2a', '1:99']) {
        await input(field(name), partial);
        expect(field(name).value, partial).toBe(partial);
        expect(length(), partial).toBe(TYPING);
        expect(error(), partial).toBeNull();
        expect(disabled(), partial).toEqual([true, true]);
        expect(slider(), partial).toEqual(before);
      }
      send(field(name), 'change');
      await settle();
      expect(length()).toBe(UNREADABLE);
      expect(slider()).toEqual(before);
    });

  test('時:分:秒を打つ途中でも、読めない間は直前に読めた位置のまま', async () => {
    await loaded();
    await enter('end', '1:22:02');
    await enter('start', '1:21:32');
    const before = slider();
    for (const partial of ['1:21:', '1:21:3']) {
      await input(field('start'), partial);
      expect(length(), partial).toBe(TYPING);
      expect(disabled(), partial).toEqual([true, true]);
      expect(slider(), partial).toEqual(before);
    }
    await input(field('start'), '1:21:40');
    expect(disabled()).toEqual([false, false]);
    expect(thumbs()).toEqual(['4900', '4922']);
  });

  test('長さが外れる理由は、打っている途中にも出る', async () => {
    await valid();
    await input(field('end'), '2:41');
    expect(length()).toBe(out(61));
  });

  test('理由は、欄を離れたときの値に戻っている間だけ出る', async () => {
    await valid();
    await enter('start', '1:99');
    expect(length()).toBe(UNREADABLE);
    await input(field('start'), '1:9');
    expect(length()).toBe(TYPING);
    await input(field('start'), '1:99');
    expect(length()).toBe(UNREADABLE);
  });

  test('読めないまま離れた欄があれば、ほかの欄を打っている間も理由が出る', async () => {
    await valid();
    await enter('start', 'abc');
    await input(field('end'), '2:20');
    expect(length()).toBe(UNREADABLE);
    await input(field('title'), 'ほげ');
    expect(length()).toBe(UNREADABLE);
  });

  test.each([['abc', '1:00'], ['1:00', '1:99'], ['abc', '1:99']])(
    '開いた直後の値（%j と %j）が読めなければ、動画の読み込み前から理由が出る', async (start, end) => {
      await render({ start, end });
      expect(length()).toBe(UNREADABLE);
      expect(times()).toEqual([start, end]);
    });

  test('動画の読み込み前でも、両方を読めない値にすると理由が出る', async () => {
    await render();
    await enter('start', 'abc');
    await enter('end', '1:99');
    expect(length()).toBe(UNREADABLE);
  });

  test('開いた直後から読めなければ、つまみは 0〜120 秒の両端に置く', async () => {
    await loaded({ url: url(A), start: 'abc', end: '1:00' });
    expect(disabled()).toEqual([true, true]);
    expect(thumbs()).toEqual(['0', '120']);
    expect(ends()).toEqual(['0:00', '2:00']);
    expect([cssVar('--from'), cssVar('--to')]).toEqual([0, 1]);
  });

  test('打っている途中に動画の長さが分かっても、NaN を写さず、値も変えない', async () => {
    const before = await valid();
    await input(field('start'), '1:');
    await duration(600);
    expect(slider()).toEqual(before);
    expect(times()).toEqual(['1:', '2:10']);
  });

  test('一度も正しくなっていなければ、0〜120 秒の両端につまみを置く', async () => {
    await loaded({ url: url(A), start: '40', end: '10' });
    expect(disabled()).toEqual([true, true]);
    expect(thumbs()).toEqual(['0', '120']);
    expect(ends()).toEqual(['0:00', '2:00']);
    expect([cssVar('--from'), cssVar('--to')]).toEqual([0, 1]);
    expect(length()).toBe(out(-30));
    await duration(15);
    expect(thumbs()).toEqual(['0', '15']);
    expect(ends()).toEqual(['0:00', '0:15']);
    expect(times()).toEqual(['40', '10']);
  });

  test('読めないまま離れた欄だけに、誤りの印（aria-invalid）が付く', async () => {
    const marks = () => [field('start'), field('end')].map((el) => el.getAttribute('aria-invalid') === 'true');
    await render();
    await enter('start', '10');
    await input(field('end'), '1:9');
    expect(marks()).toEqual([false, false]);
    await enter('end', '1:99');
    expect(marks()).toEqual([false, true]);
    await enter('end', '40');
    expect(marks()).toEqual([false, false]);
  });

  test.each([
    ['', '1:99'],
    ['1:5', ''],
  ])('片方が空なら、もう片方が読めなくても、空の理由を先に出す (%j, %j)', async (start, end) => {
    await render();
    await enter('start', start);
    await enter('end', end);
    expect(length()).toBe(EMPTY);
  });

  test('動画を読み込む前でも、片方を打てば理由が出る', async () => {
    await render();
    await enter('start', '5');
    expect(length()).toBe(EMPTY);
  });

  test('打っている途中の読めない値が変わっても、長さの欄は書き換えない（読み上げ直さない）', async () => {
    await loaded();
    await input(field('start'), ':');
    const changes: MutationRecord[] = [];
    const observer = new MutationObserver((m) => changes.push(...m));
    observer.observe($('length'), { childList: true, characterData: true, subtree: true, attributes: true });
    for (const partial of ['1:', '1:2', '1:2a']) await input(field('start'), partial);
    changes.push(...observer.takeRecords());
    observer.disconnect();
    expect(changes).toEqual([]);
  });

  test('長さの欄は、文が変わらなければ書き換えない', async () => {
    await loaded();
    const changes: MutationRecord[] = [];
    const observer = new MutationObserver((m) => changes.push(...m));
    observer.observe($('length'), { childList: true, characterData: true, subtree: true, attributes: true });
    await drag('end-slider', 30);
    await input(field('start'), '0');
    await input(field('title'), 'ほげ');
    await duration(600);
    changes.push(...observer.takeRecords());
    observer.disconnect();
    expect(changes).toEqual([]);
  });
});

describe('動画の長さ', () => {
  test('長さを超えた終了には一言添え、値は変えない', async () => {
    await loaded({ url: url(A), start: '90', end: '130' });
    await duration(100);
    expect(length()).toBe('切り抜きの長さ: 40秒（動画の長さを超えています）');
    expect(times()).toEqual(['90', '130']);
    expect(disabled()).toEqual([false, false]);
    await enter('start', '0');
    expect(length()).toBe('切り抜きの長さ: 130秒（1〜60秒にしてください）（動画の長さを超えています）');
  });

  test('onReady で分かる長さも使い、小数は切り捨てる', async () => {
    await render();
    await apiReady();
    await input(field('url'), url(A));
    player().duration = 15.7;
    await playerReady();
    expect(times()).toEqual(['0:00', '0:15']);
    expect(thumbs()).toEqual(['0', '15']);
    expect(ends()).toEqual(['0:00', '0:15']);
    expect(length()).toBe('切り抜きの長さ: 15秒');
  });

  test('0 が返っても、前の長さを保つ', async () => {
    await loaded();
    await duration(15);
    await duration(0);
    await enter('end', '20');
    expect(length()).toBe('切り抜きの長さ: 20秒（動画の長さを超えています）');
    expect(ends()[1]).toBe('0:20');
  });

  test('自動で入れた 0 と 30 は、触られていなければ動画に合わせる', async () => {
    await loaded();
    await duration(15);
    expect(times()).toEqual(['0:00', '0:15']);
    await input(field('url'), url(B));
    expect(times()).toEqual(['0:00', '0:30']);
    expect(length()).toBe('切り抜きの長さ: 30秒'); // 前の動画の長さは捨てる
    await duration(600);
    expect(times()).toEqual(['0:00', '0:30']);
    expect(ends()).toEqual(['0:00', '2:00']);
  });

  test.each(['1:', '1:99'])('自動で入った後に打った読めない値 %j は、長さが分かっても動画を替えても残る', async (v) => {
    await loaded();
    await input(field('end'), v);
    await duration(15);
    expect(times()).toEqual(['0:00', v]);
    await input(field('url'), url(B));
    expect(times()).toEqual(['0:00', v]);
  });

  test.each<[string, () => Promise<void>, string[]]>([
    ['入力欄', () => enter('end', '20'), ['0:00', '0:20']],
    ['スライダー', () => drag('end-slider', 20), ['0:00', '0:20']],
    ['再生位置のボタン', async () => {
      player().time = 20;
      await click('set-end');
    }, ['0:00', '0:20']],
  ])('%sで触った値は、別の動画に替えても直さない', async (_, touch, want) => {
    await loaded();
    await touch();
    await input(field('url'), url(B));
    await duration(15);
    expect(times()).toEqual(want);
    expect(length()).toContain('（動画の長さを超えています）');
  });

  test('正しくない間に長さが分かったら、直したときに表示範囲を取り直す', async () => {
    await loaded();
    await enter('end', '');
    await duration(100);
    await enter('end', '30');
    expect(ends()).toEqual(['0:00', '1:40']);
  });
});

describe('ボタン', () => {
  const secondsOf = (t: string) => String(t.split(':').reduce((n, p) => n * 60 + Number(p), 0));

  test.each<[number, number, string, string, string[]]>([
    [20.9, 0, '0:10', '0:40', ['0:20', '0:40']], // 収まるなら終了は動かない
    [100.4, 0, '0:00', '0:30', ['1:40', '2:10']],
    [100.4, 100, '0:00', '0:30', ['1:39', '1:40']],
    [0, 0, '1:20', '1:40', ['0:00', '0:30']],
    [100, 0, '0:00', '1:99', ['1:40', '2:10']], // もう片方が読めなければ直す
    [4892, 0, 'abc', 'abc', ['1:21:32', '1:22:02']],
  ])('再生位置 %d (長さ %d) を開始にする（元は %j と %j）', async (time, seconds, start, end, want) => {
    await loaded({ url: url(A), start, end });
    if (seconds) await duration(seconds);
    player().time = time;
    await click('set-start');
    expect(times()).toEqual(want);
    expect(thumbs()).toEqual(want.map(secondsOf));
    expect(disabled()).toEqual([false, false]);
    expect($('length').querySelector('.error')).toBeNull();
  });

  test.each<[number, number, string, string, string[]]>([
    [12.2, 0, '0:00', '0:30', ['0:00', '0:13']], // 収まるなら開始は動かない
    [100.4, 0, '0:00', '0:30', ['1:11', '1:41']],
    [100.4, 100, '0:00', '0:30', ['1:10', '1:40']],
    [0, 0, '0:10', '0:40', ['0:00', '0:01']],
    [100, 0, '1:5', '0:30', ['1:10', '1:40']], // もう片方が読めなければ直す
    [4922, 0, 'abc', 'abc', ['1:21:32', '1:22:02']],
  ])('再生位置 %d (長さ %d) を終了にする（元は %j と %j）', async (time, seconds, start, end, want) => {
    await loaded({ url: url(A), start, end });
    if (seconds) await duration(seconds);
    player().time = time;
    await click('set-end');
    expect(times()).toEqual(want);
    expect(thumbs()).toEqual(want.map(secondsOf));
    expect(disabled()).toEqual([false, false]);
  });

  test('表示範囲の外の再生位置を指定すると、範囲が追従する', async () => {
    await loaded();
    player().time = 3600;
    await click('set-start');
    expect(times()).toEqual(['1:00:00', '1:00:30']);
    expect(thumbs()).toEqual(['3600', '3630']);
    expect(ends()).toEqual(['59:15', '1:01:15']);
  });

  test('5 秒戻す・5 秒進む（0 秒より前へは行かない）', async () => {
    await loaded();
    player().time = 10;
    await click('back5');
    await click('forward5');
    player().time = 3;
    await click('back5');
    expect(player().seekTo.mock.calls).toEqual([[5, true], [15, true], [0, true]]);
  });

  test('再生中は一時停止し、それ以外は再生する', async () => {
    await loaded();
    player().state = PlayerState.PLAYING;
    await click('play');
    expect([player().pauseVideo.mock.calls.length, player().playVideo.mock.calls.length]).toEqual([1, 0]);
    for (const state of [PlayerState.PAUSED, PlayerState.ENDED, PlayerState.CUED]) {
      player().state = state;
      await click('play');
    }
    expect([player().pauseVideo.mock.calls.length, player().playVideo.mock.calls.length]).toEqual([1, 3]);
  });

  test('プレビューは、いまの動画と区間を秒の数値で渡す。逆転・空欄・読めない値では何もしない', async () => {
    await loaded();
    await enter('end', '2:10');
    await enter('start', '1:40');
    await click('preview');
    expect(player().loadVideoById.mock.calls).toEqual([[{ videoId: A, startSeconds: 100, endSeconds: 130 }]]);
    await enter('end', '90');
    await click('preview');
    await enter('end', '');
    await click('preview');
    await enter('end', '1:99');
    await click('preview');
    await input(field('end'), '2:');
    await click('preview');
    expect(player().loadVideoById).toHaveBeenCalledTimes(1);
  });
});

describe('「戻る」で作成画面に戻る', () => {
  // ブラウザは部品の後始末をせずにページを離れる。離れる瞬間の history.state を持ち帰る
  async function comeBack(props: Partial<Props> = {}) {
    const state = history.state;
    await newPage();
    history.replaceState(state, '');
    await render(props);
  }
  const typed = { url: url(A), start: '0:12', end: '0:34', title: '<"題">' };

  test('change で 4 つの値が保存され、戻ると入る', async () => {
    await render();
    for (const name of ['url', 'start', 'end', 'title'] as const) await enter(name, typed[name]);
    await comeBack();
    expect(values()).toEqual(typed);
  });

  test('change が起きなくても、送信で保存される', async () => {
    await render();
    for (const name of ['url', 'start', 'end', 'title'] as const) await input(field(name), typed[name]);
    $('clip-form').dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    await comeBack();
    expect(values()).toEqual(typed);
  });

  test('欄を離れて直した表記が保存される', async () => {
    await render();
    await enter('start', '４８９２');
    await enter('end', '81:52');
    await comeBack();
    expect(times()).toEqual(['1:21:32', '1:21:52']);
  });

  test.each(['start', 'end'] as const)('%s だけを直しても、直した表記が保存される', async (name) => {
    await render();
    await enter(name, '４８９２');
    await comeBack();
    expect(field(name).value).toBe('1:21:32');
  });

  test('欄にいるままページを離れても、打った文字がそのまま残る', async () => {
    await render();
    await input(field('start'), '81:3');
    window.dispatchEvent(new Event('pagehide'));
    await comeBack();
    expect(field('start').value).toBe('81:3');
  });

  test('読めない値もそのまま戻り、理由が出る', async () => {
    await render();
    await enter('start', '1:99');
    await enter('end', 'abc');
    await comeBack();
    expect(times()).toEqual(['1:99', 'abc']);
    expect(length()).toContain('開始と終了は 1:21:32 の形で入力してください');
  });

  test('消した値は空のまま戻る（渡された値に戻らない）', async () => {
    await render(typed);
    await enter('end', '');
    await enter('title', '');
    await comeBack(typed);
    expect(values()).toEqual({ ...typed, end: '', title: '' });
  });

  test('戻った画面は、動画を読み込んでも値を変えず、表示が入力欄と合う', async () => {
    await loaded();
    await enter('end', '1:00:30');
    await enter('start', '1:00:00');
    await comeBack();
    await apiReady();
    expect(players.map((p) => p.videoId)).toEqual([A]);
    await playerReady();
    await duration(7200);
    expect(times()).toEqual(['1:00:00', '1:00:30']);
    expect(thumbs()).toEqual(['3600', '3630']);
    expect(length()).toBe('切り抜きの長さ: 30秒');
  });

  test('自動で入れた 0:00 と 0:30 も保存される', async () => {
    await render();
    await apiReady();
    await input(field('url'), url(A));
    await comeBack();
    expect(values()).toEqual({ url: url(A), start: '0:00', end: '0:30', title: '' });
  });

  test('長さが分かって直した終了も保存される', async () => {
    await loaded();
    await duration(15);
    await comeBack();
    expect(times()).toEqual(['0:00', '0:15']);
  });

  test.each([
    ['set-start', ['1:40', '2:10']],
    ['set-end', ['1:10', '1:40']],
  ])('%s のボタンだけで変えた値も保存される', async (id, want) => {
    await loaded({ url: url(A), start: '0:10', end: '0:40', title: 't' });
    player().time = 100;
    await click(id);
    await comeBack();
    expect(values()).toEqual({ url: url(A), start: want[0], end: want[1], title: 't' });
  });

  // エラー画面は POST /clips の応答。/clips のまま保存すると、戻ったときに GET /clips になって 405 が出る
  test('エラー画面で保存すると、戻る先が /new になる', async () => {
    history.replaceState(null, '', '/clips');
    await render(typed);
    await enter('title', '直した題');
    expect(location.pathname).toBe('/new');
    await comeBack();
    expect(values()).toEqual({ ...typed, title: '直した題' });
  });

  test('つまみは、動かしている間は保存せず、離したら保存する', async () => {
    await loaded();
    const replace = vi.spyOn(history, 'replaceState');
    for (let v = 31; v <= 50; v++) await drag('end-slider', v);
    expect(replace).not.toHaveBeenCalled();
    await release('end-slider');
    replace.mockRestore();
    await comeBack();
    expect(times()).toEqual(['0:00', '0:50']);
  });
});

describe('上の段（動画全体のシークバー）', () => {
  // Chromium は「戻る」で range の値を復元するとき、後から出る上の段の分だけずらして入れてしまう。jsdom では再現しない
  test('ブラウザに、つまみの値を復元させない', async () => {
    await loaded();
    await duration(7200);
    const ranges = [...document.querySelectorAll<HTMLInputElement>('input[type=range]')];
    expect(ranges).toHaveLength(3);
    for (const el of ranges) expect(el.getAttribute('autocomplete'), el.id).toBe('off');
  });

  test('2 本のバーが何かを、時刻の行の中央に出す', async () => {
    await loaded();
    await duration(7200);
    const row = (id: string) => [...$(id).parentElement!.children].map((el) => el.textContent?.trim());
    expect(row('overview-min')).toEqual(['0:00', '動画全体', '2:00:00']);
    expect(row('view-min')).toEqual(['0:00', '細かく調整', '2:00']);
  });

  const bar = () => $<HTMLInputElement>('overview-slider');
  const barShown = () => shown(document.getElementById('overview-slider'));
  // 枠の位置・全体の終わり・読み上げ・両端の時刻
  const overview = () => ({
    min: bar().min,
    max: bar().max,
    value: bar().value,
    text: bar().getAttribute('aria-valuetext'),
    ends: [$('overview-min').textContent?.trim(), $('overview-max').textContent?.trim()],
  });
  const at = (value: number, max: number, text: string, right: string) =>
    ({ min: '0', max: String(max), value: String(value), text, ends: ['0:00', right] });
  // --frame を置く要素は問わない
  const frame = () => {
    for (let el: HTMLElement | null = bar(); el; el = el.parentElement) {
      const v = el.style.getPropertyValue('--frame');
      if (v) return Number(v);
    }
    throw new Error('--frame not found');
  };
  const moveFrame = (value: number) => input(bar(), String(value));
  async function releaseFrame() {
    send(bar(), 'change');
    await settle();
  }
  async function long(seconds = 7200, props: Partial<Props> = {}) {
    await loaded(props);
    await duration(seconds);
  }
  // 1:00:00〜1:00:30 を選んだ状態。枠は 59:15 から
  async function middle() {
    await long();
    await enter('end', '1:00:30');
    await enter('start', '1:00:00');
    expect(overview()).toEqual(at(3555, 7080, '59:15 から 1:01:15', '2:00:00'));
  }

  test('2 時間の動画では、動画全体の長さと、下の段の 2 分間の枠を示す', async () => {
    await long();
    expect(barShown()).toBe(true);
    expect([bar().type, bar().step, bar().getAttribute('aria-label')]).toEqual(['range', '1', '表示する範囲']);
    expect(bar().disabled).toBe(false);
    expect(bar().getAttribute('tabindex')).not.toBe('-1');
    expect(overview()).toEqual(at(0, 7080, '0:00 から 2:00', '2:00:00'));
    expect(ends()).toEqual(['0:00', '2:00']);
    expect(frame()).toBeCloseTo(120 / 7200, 6);
  });

  test('プレーヤーに重ねず、プレーヤーと下の段の間に置き、フォームで送る値は増やさない', async () => {
    await long();
    expect(bar().closest('#player-wrap')).toBeNull();
    const follows = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    expect(follows($('player-wrap'), bar())).toBe(true);
    expect(follows(bar(), $('start-slider'))).toBe(true);
    expect([...new FormData($<HTMLFormElement>('clip-form')).keys()].sort()).toEqual(['end', 'start', 'title', 'url']);
  });

  test.each([0, 15, 100, 120])('長さ %d 秒（0 は不明）では、終了の値に関係なく出さない', async (seconds) => {
    await loaded();
    if (seconds) await duration(seconds);
    expect(barShown()).toBe(false);
    for (const [start, end] of [['1:40', '2:10'], ['1:00:00', '1:00:30']]) {
      await enter('end', end);
      await enter('start', start);
      expect(barShown(), end).toBe(false);
    }
  });

  test('121 秒の動画では出る', async () => {
    await long(121);
    expect(barShown()).toBe(true);
    expect(overview()).toEqual(at(0, 1, '0:00 から 2:00', '2:01'));
  });

  test.each<[number, string]>([[120, '2:00'], [100, '1:40']])(
    '%d 秒の動画では、区間が中にあれば下の段に動画全体が出る', async (seconds, right) => {
      await long(seconds);
      await enter('end', right);
      await enter('start', '1:00');
      expect(ends()).toEqual(['0:00', right]);
    });

  test('枠を動かすと、区間が長さを保って中央に移り、入力欄・つまみ・両端の時刻が変わる', async () => {
    await long();
    await moveFrame(3600);
    expect(times()).toEqual(['1:00:45', '1:01:15']);
    expect(thumbs()).toEqual(['3645', '3675']);
    expect(ends()).toEqual(['1:00:00', '1:02:00']);
    expect(overview()).toEqual(at(3600, 7080, '1:00:00 から 1:02:00', '2:00:00'));
    expect(length()).toBe('切り抜きの長さ: 30秒');
    expect(disabled()).toEqual([false, false]);
  });

  test.each<[string, string[]]>([
    ['0:01', ['1:00:59', '1:01:00']],
    ['0:29', ['1:00:45', '1:01:14']],
    ['1:00', ['1:00:30', '1:01:30']],
  ])('終了 %s の区間は、枠を動かしても同じ長さ', async (end, want) => {
    await long();
    await enter('end', end);
    await moveFrame(3600);
    expect(times()).toEqual(want);
  });

  test('枠を左端と右端に置いても、区間は動画の中に収まる', async () => {
    await long();
    await moveFrame(7080);
    expect(times()).toEqual(['1:58:45', '1:59:15']);
    expect(ends()).toEqual(['1:58:00', '2:00:00']);
    expect(overview()).toEqual(at(7080, 7080, '1:58:00 から 2:00:00', '2:00:00'));
    await moveFrame(0);
    expect(times()).toEqual(['0:45', '1:15']);
    expect(overview()).toEqual(at(0, 7080, '0:00 から 2:00', '2:00:00'));
  });

  test.each([PlayerState.UNSTARTED, PlayerState.PAUSED])(
    '動かしている間は seekTo せず、離したときに開始位置へ 1 回だけ移る（状態 %d）', async (state) => {
      await loaded();
      await duration(7200);
      player().state = state;
      for (const v of [100, 2000, 3600]) await moveFrame(v);
      expect(player().seekTo).not.toHaveBeenCalled();
      await releaseFrame();
      expect(player().seekTo.mock.calls).toEqual([[3645, true]]);
      // 再生と停止は seekTo の標準の動きに任せる
      expect(player().playVideo).not.toHaveBeenCalled();
      expect(player().pauseVideo).not.toHaveBeenCalled();
      expect(player().loadVideoById).not.toHaveBeenCalled();
    });

  // 29 秒にするのは、離したときに区間から枠を取り直すと 1 秒ずれて分かるため
  test.each<[number, string[]]>([[3600, ['1:00:45', '1:01:14']], [7080, ['1:58:45', '1:59:14']]])(
    '離しても、置いた枠（%d 秒）と区間は変わらない', async (min, want) => {
      await long();
      await enter('end', '0:29');
      await moveFrame(min);
      const before = overview();
      await releaseFrame();
      expect(overview()).toEqual(before);
      expect(bar().value).toBe(String(min));
      expect(times()).toEqual(want);
    });

  test('キーボードで 1 秒ずつ動かすと、押すたびに区間が移り、動画も移る', async () => {
    await middle();
    for (const v of [3556, 3557]) {
      await moveFrame(v);
      await releaseFrame();
    }
    expect(times()).toEqual(['1:00:02', '1:00:32']);
    expect(overview()).toEqual(at(3557, 7080, '59:17 から 1:01:17', '2:00:00'));
    expect(player().seekTo.mock.calls).toEqual([[3601, true], [3602, true]]);
  });

  test('枠を動かした値は、別の動画に替えても、長さが分かっても直さない', async () => {
    await long();
    await moveFrame(3600);
    await releaseFrame();
    await input(field('url'), url(B));
    expect(times()).toEqual(['1:00:45', '1:01:15']);
    await duration(15);
    expect(times()).toEqual(['1:00:45', '1:01:15']);
  });

  test('時間を直接入力して区間が枠の外に出るか端に触れると、枠も移る', async () => {
    await long();
    await enter('end', '1:50');
    await enter('start', '1:30');
    expect(overview()).toEqual(at(0, 7080, '0:00 から 2:00', '2:00:00')); // 枠の中なら動かない
    await enter('end', '2:00'); // 右端に触れる
    expect(overview()).toEqual(at(45, 7080, '0:45 から 2:45', '2:00:00'));
    await enter('end', '1:00:30');
    await enter('start', '1:00:00');
    expect(overview()).toEqual(at(3555, 7080, '59:15 から 1:01:15', '2:00:00'));
  });

  test.each<[string, string[], number, string]>([
    ['set-start', ['1:23:20', '1:23:50'], 4955, '1:22:35 から 1:24:35'],
    ['set-end', ['1:22:50', '1:23:20'], 4925, '1:22:05 から 1:24:05'],
  ])('%s で区間が枠の外に出ると、枠も移る', async (id, want, min, text) => {
    await long();
    player().time = 5000;
    await click(id);
    expect(times()).toEqual(want);
    expect(overview()).toEqual(at(min, 7080, text, '2:00:00'));
  });

  test('下の段のつまみを端まで動かして離すと枠がずれる。動かしている間はずれない', async () => {
    await middle();
    await drag('start-slider', 3629);
    await drag('end-slider', 3675);
    expect(overview()).toEqual(at(3555, 7080, '59:15 から 1:01:15', '2:00:00'));
    await release('end-slider');
    expect(overview()).toEqual(at(3592, 7080, '59:52 から 1:01:52', '2:00:00'));
    expect(ends()).toEqual(['59:52', '1:01:52']);
    expect(times()).toEqual(['1:00:29', '1:01:15']);
  });

  test('区間が正しくない間は操作できず、枠は最後の正しい位置のまま。直すと操作できる', async () => {
    await middle();
    const before = overview();
    for (const bad of ['', 'abc', '2:00:00', '3:00:00', '59:00']) {
      await enter('end', bad);
      expect(bar().disabled, bad).toBe(true);
      expect(overview(), bad).toEqual(before);
    }
    await input(field('end'), '1:');
    expect(bar().disabled).toBe(true);
    expect(overview()).toEqual(before);
    await enter('end', '1:00:40');
    expect(bar().disabled).toBe(false);
  });

  test('開いた直後から正しくなければ、操作できない', async () => {
    await long(7200, { url: url(A), start: '40', end: '10' });
    expect(barShown()).toBe(true);
    expect(bar().disabled).toBe(true);
  });

  test('終了が長さを超える区間では右端が枠の右端になり、← で動かすと動画の中に戻る', async () => {
    await long();
    await enter('end', '2:00:50');
    await enter('start', '2:00:00');
    expect(overview()).toEqual(at(7130, 7130, '1:58:50 から 2:00:50', '2:00:50'));
    expect(ends()).toEqual(['1:58:50', '2:00:50']);
    expect(frame()).toBeCloseTo(120 / 7250, 6);
    await moveFrame(7129);
    expect(overview()).toEqual(at(7080, 7080, '1:58:00 から 2:00:00', '2:00:00'));
    expect(ends()).toEqual(['1:58:00', '2:00:00']);
    expect(times()).toEqual(['1:58:35', '1:59:25']);
    expect(thumbs()).toEqual(['7115', '7165']);
    expect(frame()).toBeCloseTo(120 / 7200, 6);
  });

  test('超えていた終了を縮めても、下の段が超えている間は、全体の終わりを先に縮めない', async () => {
    await long();
    await enter('end', '2:00:10');
    await enter('start', '1:59:20');
    const before = overview();
    expect(before).toEqual(at(7090, 7090, '1:58:10 から 2:00:10', '2:00:10'));
    await enter('end', '1:59:50');
    expect(ends()).toEqual(['1:58:10', '2:00:10']);
    expect(overview()).toEqual(before);
    expect(thumbs()).toEqual(['7160', '7190']);
    // 読めない終了を打っても混ざらない
    await input(field('end'), '9:00:0');
    expect(overview()).toEqual(before);
  });

  test('動画を替えると、新しい長さに合わせる', async () => {
    await long();
    await input(field('url'), url(B));
    expect(barShown()).toBe(false); // 長さがまだ分からない
    await duration(300);
    expect(barShown()).toBe(true);
    expect(overview()).toEqual(at(0, 180, '0:00 から 2:00', '5:00'));
    await input(field('url'), url(C));
    await duration(100);
    expect(barShown()).toBe(false);
  });

  test('枠を動かしている間は保存せず、離すと保存し、「戻る」で残る', async () => {
    await long();
    const replace = vi.spyOn(history, 'replaceState');
    for (const v of [100, 2000, 3600]) await moveFrame(v);
    expect(replace).not.toHaveBeenCalled();
    await releaseFrame();
    expect(replace).toHaveBeenCalled();
    replace.mockRestore();

    const state = history.state;
    await newPage();
    history.replaceState(state, '');
    await loaded({ url: url(A) });
    await duration(7200);
    expect(times()).toEqual(['1:00:45', '1:01:15']);
    expect(overview()).toEqual(at(3600, 7080, '1:00:00 から 1:02:00', '2:00:00'));
  });
});
