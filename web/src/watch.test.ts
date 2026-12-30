// クリップのページ。再生の数え方が watch.js のときと変わらないことを、偽の YT と fetch で確かめる。
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

type Options = {
  host?: string;
  videoId?: string;
  playerVars?: Record<string, unknown>;
  events?: { onReady?: (e: unknown) => void; onStateChange?: (e: unknown) => void };
};

const PlayerState = { UNSTARTED: -1, ENDED: 0, PLAYING: 1, PAUSED: 2, BUFFERING: 3, CUED: 5 };

let players: FakePlayer[];
let fetchMock: ReturnType<typeof vi.fn>;

class FakePlayer {
  options: Options;
  constructor(target: string | HTMLElement, options: Options) {
    const el = typeof target === 'string' ? document.getElementById(target) : target;
    if (!el) throw new Error('player target not found');
    // 本物は対象の要素を iframe に置き換える（data-* は読めなくなる）
    const frame = document.createElement('iframe');
    frame.id = el.id;
    el.replaceWith(frame);
    this.options = options;
    players.push(this);
  }
  change(data: number) {
    this.options.events?.onStateChange?.({ target: this, data });
  }
}

const api = window as unknown as { onYouTubeIframeAPIReady?: () => void };

async function settle() {
  for (let i = 0; i < 3; i++) await new Promise((r) => setTimeout(r, 0));
}

async function open() {
  await import('./watch');
  await settle();
}

async function apiReady() {
  vi.stubGlobal('YT', { Player: FakePlayer, PlayerState });
  expect(api.onYouTubeIframeAPIReady, 'window.onYouTubeIframeAPIReady').toBeTypeOf('function');
  api.onYouTubeIframeAPIReady!();
  await settle();
}

beforeEach(() => {
  vi.resetModules();
  delete api.onYouTubeIframeAPIReady;
  players = [];
  fetchMock = vi.fn(() => Promise.resolve(new Response(null, { status: 204 })));
  vi.stubGlobal('fetch', fetchMock);
  document.head.innerHTML = '';
  document.body.innerHTML =
    '<div class="player-box"><div id="player" data-clip-id="abc1234567" data-video-id="dQw4w9WgXcQ" data-start="10" data-end="40"></div></div>';
});

afterEach(() => {
  vi.unstubAllGlobals();
});

test('API を読み込み、クリップの区間でプレーヤーを作る', async () => {
  await open();
  expect(document.querySelector('script[src="https://www.youtube.com/iframe_api"]')).not.toBeNull();
  expect(players).toHaveLength(0);
  await apiReady();
  expect(players).toHaveLength(1);
  expect(players[0].options.host).toBe('https://www.youtube-nocookie.com');
  expect(players[0].options.videoId).toBe('dQw4w9WgXcQ');
  expect(players[0].options.playerVars).toEqual({ start: 10, end: 40, rel: 0, playsinline: 1 });
});

test('表示しただけ、再生以外の状態では、再生を記録しない', async () => {
  await open();
  await apiReady();
  players[0].options.events?.onReady?.({ target: players[0] });
  for (const s of [PlayerState.UNSTARTED, PlayerState.CUED, PlayerState.BUFFERING, PlayerState.PAUSED, PlayerState.ENDED]) {
    players[0].change(s);
  }
  await settle();
  expect(fetchMock).not.toHaveBeenCalled();
});

test('再生が始まったときに 1 回だけ記録を送る', async () => {
  await open();
  await apiReady();
  players[0].change(PlayerState.PLAYING);
  players[0].change(PlayerState.PAUSED);
  players[0].change(PlayerState.PLAYING);
  players[0].change(PlayerState.ENDED);
  players[0].change(PlayerState.PLAYING);
  await settle();
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(fetchMock).toHaveBeenCalledWith('/c/abc1234567/view', { method: 'POST', keepalive: true });
});

test('記録に失敗しても例外にならず、再送しない', async () => {
  // vi.fn が返す Promise の reject は未処理として報告されないので、素の関数で数える
  let calls = 0;
  vi.stubGlobal('fetch', () => {
    calls++;
    return Promise.reject(new TypeError('offline'));
  });
  await open();
  await apiReady();
  players[0].change(PlayerState.PLAYING);
  await settle(); // 捕まえていない reject は Vitest が失敗にする
  players[0].change(PlayerState.PLAYING);
  await settle();
  expect(calls).toBe(1);
});
