// 区間の計算（Svelte にも画面にも依存しない）。元の web/range.test.js の 17 件を引き継ぐ。
import { expect, test } from 'vitest';
import * as R from './range';

const LENGTH = '1〜60秒にしてください';

test('moveStart は 1〜60 秒、0 以上で止まる', () => {
  expect(R.moveStart(20, 40), '範囲内はそのまま').toBe(20);
  expect(R.moveStart(10, 70), '60 秒ちょうど').toBe(10);
  expect(R.moveStart(9, 70), '61 秒は 60 秒で止まる').toBe(10);
  expect(R.moveStart(69, 70), '1 秒ちょうど').toBe(69);
  expect(R.moveStart(70, 70), '0 秒は 1 秒で止まる').toBe(69);
  expect(R.moveStart(90, 70), '逆転は 1 秒で止まる').toBe(69);
  expect(R.moveStart(0, 30)).toBe(0);
  expect(R.moveStart(-1, 30), '0 未満にならない').toBe(0);
});

test('moveEnd は 1〜60 秒で止まる', () => {
  expect(R.moveEnd(40, 20), '範囲内はそのまま').toBe(40);
  expect(R.moveEnd(70, 10), '60 秒ちょうど').toBe(70);
  expect(R.moveEnd(71, 10), '61 秒は 60 秒で止まる').toBe(70);
  expect(R.moveEnd(11, 10), '1 秒ちょうど').toBe(11);
  expect(R.moveEnd(10, 10), '0 秒は 1 秒で止まる').toBe(11);
  expect(R.moveEnd(0, 10), '逆転は 1 秒で止まる').toBe(11);
});

test('isValid', () => {
  for (const [s, e] of [[0, 1], [10, 11], [0, 60], [3600, 3660]]) {
    expect(R.isValid(s, e), `${s}-${e}`).toBe(true);
  }
  for (const [s, e] of [[10, 10], [0, 61], [40, 10], [-1, 10], [0, 30.5], [0.5, 30],
    [NaN, 30], [0, NaN], [NaN, NaN]]) {
    expect(R.isValid(s, e), `${s}-${e}`).toBe(false);
  }
});

// 空欄と読めない値の理由は、入力欄の文字列を持つ画面の側で決める（NewClip.test.ts）
test('problem は長さが外れた理由だけを返す', () => {
  const cases: [number, number, string][] = [
    [10, 40, ''],
    [0, 1, ''],
    [0, 60, ''],
    [0, 61, LENGTH],
    [40, 10, LENGTH],
    [10, 10, LENGTH],
  ];
  for (const [s, e, want] of cases) {
    expect(R.problem(s, e), `problem(${s}, ${e})`).toBe(want);
  }
  // 画面が渡さない値では、長さ以外の理由の文を返さないことだけを見る
  for (const [s, e] of [[NaN, 40], [10, NaN], [NaN, NaN], [-1, 10], [0, 30.5], [1.5, 30]]) {
    expect(['', LENGTH], `problem(${s}, ${e})`).toContain(R.problem(s, e));
  }
});

test('startAt は切り捨て、動画の長さの 1 秒手前まで', () => {
  expect(R.startAt(100.4, 100)).toBe(99);
  expect(R.startAt(100, 100)).toBe(99);
  expect(R.startAt(50.9, 100)).toBe(50);
  expect(R.startAt(12.7, 0), '長さが不明').toBe(12);
  expect(R.startAt(7200.5, 0), '長さが不明なら上限なし').toBe(7200);
  expect(R.startAt(0, 100)).toBe(0);
  expect(R.startAt(0, 0)).toBe(0);
});

test('endAt は切り上げ、動画の長さまで、最低 1', () => {
  expect(R.endAt(100.4, 100)).toBe(100);
  expect(R.endAt(50.1, 100)).toBe(51);
  expect(R.endAt(50, 100)).toBe(50);
  expect(R.endAt(12.7, 0), '長さが不明').toBe(13);
  expect(R.endAt(0, 100)).toBe(1);
  expect(R.endAt(0, 0)).toBe(1);
});

test('endFor は開始の 30 秒後。動画の終わりまで、最低でも開始 + 1', () => {
  expect(R.endFor(0, 0)).toBe(30);
  expect(R.endFor(3600, 0)).toBe(3630);
  expect(R.endFor(3600, 7200)).toBe(3630);
  expect(R.endFor(0, 15), '30 秒より短い動画').toBe(15);
  expect(R.endFor(7190, 7200)).toBe(7200);
  expect(R.endFor(100, 100), '動画の終わりちょうど').toBe(101);
});

test('startFor は終了の 30 秒前。0 未満にしない', () => {
  expect(R.startFor(3630)).toBe(3600);
  expect(R.startFor(30)).toBe(0);
  expect(R.startFor(10)).toBe(0);
  expect(R.startFor(1)).toBe(0);
});

// view の結果が満たすべき条件
function checkView(v: { min: number; max: number }, start: number, end: number, duration: number) {
  const label = `view(${start}, ${end}, ${duration}) = ${JSON.stringify(v)}`;
  expect(Number.isInteger(v.min) && Number.isInteger(v.max), label).toBe(true); // step=1 のスライダーに使う
  expect(v.min >= 0, label).toBe(true);
  expect(v.min <= start && end <= v.max, `${label}: 区間が範囲の外`).toBe(true);
  expect(v.max - v.min <= 120, `${label}: 120 秒を超える`).toBe(true);
  if (duration > 0) expect(v.max <= Math.max(duration, end), `${label}: 動画の長さを超える`).toBe(true);
}

// 区間が中央に来ている（端数の丸めは 1 秒まで許す）
function checkCentered(v: { min: number; max: number }, start: number, end: number) {
  expect(Math.abs((v.min + v.max) / 2 - (start + end) / 2) <= 1,
    `${JSON.stringify(v)} は ${start}-${end} が中央でない`).toBe(true);
}

test('view: どの動画の長さでも区間を含み、120 秒以下', () => {
  const byDuration: Record<number, number[][]> = {
    0: [[0, 30], [0, 1], [50, 110], [3600, 3630], [7199, 7200]],
    15: [[0, 15], [0, 1], [14, 15]],
    100: [[0, 30], [40, 100], [99, 100]],
    7200: [[0, 60], [100, 160], [3600, 3630], [7140, 7200], [7199, 7200]],
  };
  for (const [d, ranges] of Object.entries(byDuration)) {
    const duration = Number(d);
    for (const [s, e] of ranges) checkView(R.view(s, e, duration, null), s, e, duration);
  }
});

test('view: 取り直すと区間が中央。0 秒と動画の長さからはみ出さない', () => {
  const mid = R.view(3600, 3630, 7200, null);
  expect(mid.max - mid.min).toBe(120);
  checkCentered(mid, 3600, 3630);

  const unknown = R.view(3600, 3630, 0, null);
  expect(unknown.max - unknown.min).toBe(120);
  checkCentered(unknown, 3600, 3630);

  expect(R.view(0, 30, 0, null)).toEqual({ min: 0, max: 120 });
  expect(R.view(0, 30, 7200, null)).toEqual({ min: 0, max: 120 });
  expect(R.view(7170, 7200, 7200, null)).toEqual({ min: 7080, max: 7200 });
  expect(R.view(0, 15, 15, null)).toEqual({ min: 0, max: 15 });
  expect(R.view(40, 70, 100, null)).toEqual({ min: 0, max: 100 });
});

test('view: つまみが端に触れていなければ、表示範囲は変わらない', () => {
  const current = { min: 1000, max: 1180 };
  for (const [s, e] of [[1001, 1030], [1080, 1110], [1150, 1179]]) {
    expect(R.view(s, e, 7200, current), `${s}-${e}`).toEqual(current);
  }
});

test('view: 0 秒と上限の端は、触れていても変わらない', () => {
  expect(R.view(0, 30, 7200, { min: 0, max: 180 })).toEqual({ min: 0, max: 180 });
  expect(R.view(7170, 7200, 7200, { min: 7020, max: 7200 })).toEqual({ min: 7020, max: 7200 });
  expect(R.view(0, 15, 15, { min: 0, max: 15 })).toEqual({ min: 0, max: 15 });
});

test('view: 端に触れたら取り直す', () => {
  const current = { min: 1000, max: 1180 };
  for (const [s, e] of [[1000, 1030], [1150, 1180]]) {
    const v = R.view(s, e, 7200, current);
    checkView(v, s, e, 7200);
    checkCentered(v, s, e);
  }
  // 長さが不明なら上限は無いので、右端も取り直す
  const v = R.view(150, 180, 0, { min: 0, max: 180 });
  checkView(v, 150, 180, 0);
  checkCentered(v, 150, 180);
});

test('view: 範囲の外の区間には追従する', () => {
  const current = { min: 0, max: 180 };
  for (const [s, e] of [[3600, 3630], [170, 200], [181, 182]]) {
    const v = R.view(s, e, 7200, current);
    checkView(v, s, e, 7200);
    checkCentered(v, s, e);
  }
  const back = R.view(10, 40, 7200, { min: 3525, max: 3705 });
  expect(back).toEqual({ min: 0, max: 120 });
});

test('view: 終了が動画の長さを超えていても範囲に入る', () => {
  for (const [s, e, d] of [[90, 130, 100], [0, 30, 15], [7190, 7230, 7200], [200, 230, 100]]) {
    checkView(R.view(s, e, d, null), s, e, d);
    checkView(R.view(s, e, d, { min: 0, max: Math.min(d, 120) }), s, e, d);
  }
});

test('initialView: 0〜120 秒。分かっている長さが短ければ、そこまで', () => {
  for (const [duration, max] of [[0, 120], [15, 15], [120, 120], [180, 120], [7200, 120]]) {
    expect(R.initialView(duration), `initialView(${duration})`).toEqual({ min: 0, max });
  }
});

test('moveView: 枠の左端を置き、長さを保って区間を中央に置く（半端は切り捨て）', () => {
  const cases: [number, number, number, number][] = [
    // 元の開始, 元の終了, 新しい開始, 新しい終了
    [0, 30, 3645, 3675],
    [10, 11, 3659, 3660], // 1 秒
    [100, 129, 3645, 3674], // 29 秒
    [5000, 5060, 3630, 3690], // 60 秒
  ];
  for (const [s, e, start, end] of cases) {
    expect(R.moveView(3600, s, e, 7200), `${s}-${e}`).toEqual({ view: { min: 3600, max: 3720 }, start, end });
  }
});

test('moveView: 左端は 0 〜 長さ − 120 に収め、区間は必ず動画の中に入る', () => {
  expect(R.moveView(0, 3600, 3630, 7200)).toEqual({ view: { min: 0, max: 120 }, start: 45, end: 75 });
  expect(R.moveView(-5, 3600, 3630, 7200)).toEqual({ view: { min: 0, max: 120 }, start: 45, end: 75 });
  expect(R.moveView(7080, 0, 30, 7200)).toEqual({ view: { min: 7080, max: 7200 }, start: 7125, end: 7155 });
  // 元の区間が動画の終わりを超えていても、動かした後は中に入る
  expect(R.moveView(7129, 7200, 7250, 7200)).toEqual({ view: { min: 7080, max: 7200 }, start: 7115, end: 7165 });
  expect(R.moveView(50, 0, 60, 121)).toEqual({ view: { min: 1, max: 121 }, start: 31, end: 91 });
  for (const len of [1, 29, 60]) {
    for (const min of [-1, 0, 7080, 7081, 99999]) {
      const r = R.moveView(min, 100, 100 + len, 7200);
      const label = `moveView(${min}, 長さ ${len}) = ${JSON.stringify(r)}`;
      expect(r.view.max - r.view.min, label).toBe(120);
      expect(r.end - r.start, label).toBe(len);
      expect(r.view.min >= 0 && r.view.max <= 7200, label).toBe(true);
      expect(r.start >= r.view.min && r.end <= r.view.max, label).toBe(true);
    }
  }
});
