// 実行: node --test web/range.test.js（Node 標準だけを使う）
'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// ブラウザ向けの素のスクリプトなので、読み込んでグローバルの ClipRange を取り出す
const file = path.join(__dirname, 'static', 'range.js');
vm.runInThisContext(fs.readFileSync(file, 'utf8'), { filename: file });
const R = vm.runInThisContext('ClipRange');

const EMPTY = '開始と終了を入力してください';
const NOT_INT = '開始と終了は0以上の整数にしてください';
const LENGTH = '1〜60秒にしてください';

test('moveStart は 1〜60 秒、0 以上で止まる', () => {
  assert.equal(R.moveStart(20, 40), 20, '範囲内はそのまま');
  assert.equal(R.moveStart(10, 70), 10, '60 秒ちょうど');
  assert.equal(R.moveStart(9, 70), 10, '61 秒は 60 秒で止まる');
  assert.equal(R.moveStart(69, 70), 69, '1 秒ちょうど');
  assert.equal(R.moveStart(70, 70), 69, '0 秒は 1 秒で止まる');
  assert.equal(R.moveStart(90, 70), 69, '逆転は 1 秒で止まる');
  assert.equal(R.moveStart(0, 30), 0);
  assert.equal(R.moveStart(-1, 30), 0, '0 未満にならない');
});

test('moveEnd は 1〜60 秒で止まる', () => {
  assert.equal(R.moveEnd(40, 20), 40, '範囲内はそのまま');
  assert.equal(R.moveEnd(70, 10), 70, '60 秒ちょうど');
  assert.equal(R.moveEnd(71, 10), 70, '61 秒は 60 秒で止まる');
  assert.equal(R.moveEnd(11, 10), 11, '1 秒ちょうど');
  assert.equal(R.moveEnd(10, 10), 11, '0 秒は 1 秒で止まる');
  assert.equal(R.moveEnd(0, 10), 11, '逆転は 1 秒で止まる');
});

test('isValid', () => {
  for (const [s, e] of [[0, 1], [10, 11], [0, 60], [3600, 3660]]) {
    assert.equal(R.isValid(s, e), true, `${s}-${e}`);
  }
  for (const [s, e] of [[10, 10], [0, 61], [40, 10], [-1, 10], [0, 30.5], [0.5, 30],
    [NaN, 30], [0, NaN], [NaN, NaN]]) {
    assert.equal(R.isValid(s, e), false, `${s}-${e}`);
  }
});

test('problem は理由の文を上から順に判定して返す', () => {
  const cases = [
    [10, 40, ''],
    [0, 60, ''],
    [NaN, 40, EMPTY],
    [10, NaN, EMPTY],
    [NaN, NaN, EMPTY],
    [NaN, -1.5, EMPTY],
    [-1, 10, NOT_INT],
    [0, 30.5, NOT_INT],
    [1.5, 30, NOT_INT],
    [0, -5, LENGTH], // 負の終了は「逆転」になる
    [-1, 100, NOT_INT], // 長さより先に整数と符号を見る
    [0, 61, LENGTH],
    [40, 10, LENGTH],
    [10, 10, LENGTH],
  ];
  for (const [s, e, want] of cases) {
    assert.equal(R.problem(s, e), want, `problem(${s}, ${e})`);
  }
});

test('startAt は切り捨て、動画の長さの 1 秒手前まで', () => {
  assert.equal(R.startAt(100.4, 100), 99);
  assert.equal(R.startAt(100, 100), 99);
  assert.equal(R.startAt(50.9, 100), 50);
  assert.equal(R.startAt(12.7, 0), 12, '長さが不明');
  assert.equal(R.startAt(7200.5, 0), 7200, '長さが不明なら上限なし');
  assert.equal(R.startAt(0, 100), 0);
  assert.equal(R.startAt(0, 0), 0);
});

test('endAt は切り上げ、動画の長さまで、最低 1', () => {
  assert.equal(R.endAt(100.4, 100), 100);
  assert.equal(R.endAt(50.1, 100), 51);
  assert.equal(R.endAt(50, 100), 50);
  assert.equal(R.endAt(12.7, 0), 13, '長さが不明');
  assert.equal(R.endAt(0, 100), 1);
  assert.equal(R.endAt(0, 0), 1);
});

test('endFor は開始の 30 秒後。動画の終わりまで、最低でも開始 + 1', () => {
  assert.equal(R.endFor(0, 0), 30);
  assert.equal(R.endFor(3600, 0), 3630);
  assert.equal(R.endFor(3600, 7200), 3630);
  assert.equal(R.endFor(0, 15), 15, '30 秒より短い動画');
  assert.equal(R.endFor(7190, 7200), 7200);
  assert.equal(R.endFor(100, 100), 101, '動画の終わりちょうど');
});

test('startFor は終了の 30 秒前。0 未満にしない', () => {
  assert.equal(R.startFor(3630), 3600);
  assert.equal(R.startFor(30), 0);
  assert.equal(R.startFor(10), 0);
  assert.equal(R.startFor(1), 0);
});

// view の結果が満たすべき条件
function checkView(v, start, end, duration) {
  const label = `view(${start}, ${end}, ${duration}) = ${JSON.stringify(v)}`;
  assert.ok(Number.isInteger(v.min) && Number.isInteger(v.max), label); // step=1 のスライダーに使う
  assert.ok(v.min >= 0, label);
  assert.ok(v.min <= start && end <= v.max, `${label}: 区間が範囲の外`);
  assert.ok(v.max - v.min <= 180, `${label}: 180 秒を超える`);
  if (duration > 0) assert.ok(v.max <= Math.max(duration, end), `${label}: 動画の長さを超える`);
}

// 区間が中央に来ている（端数の丸めは 1 秒まで許す）
function checkCentered(v, start, end) {
  assert.ok(Math.abs((v.min + v.max) / 2 - (start + end) / 2) <= 1,
    `${JSON.stringify(v)} は ${start}-${end} が中央でない`);
}

test('view: どの動画の長さでも区間を含み、180 秒以下', () => {
  const byDuration = {
    0: [[0, 30], [0, 1], [50, 110], [3600, 3630], [7199, 7200]],
    15: [[0, 15], [0, 1], [14, 15]],
    100: [[0, 30], [40, 100], [99, 100]],
    7200: [[0, 60], [100, 160], [3600, 3630], [7140, 7200], [7199, 7200]],
  };
  for (const [d, ranges] of Object.entries(byDuration)) {
    const duration = Number(d);
    for (const [s, e] of ranges) checkView(R.view(s, e, duration), s, e, duration);
  }
});

test('view: 取り直すと区間が中央。0 秒と動画の長さからはみ出さない', () => {
  const mid = R.view(3600, 3630, 7200);
  assert.equal(mid.max - mid.min, 180);
  checkCentered(mid, 3600, 3630);

  const unknown = R.view(3600, 3630, 0);
  assert.equal(unknown.max - unknown.min, 180);
  checkCentered(unknown, 3600, 3630);

  assert.deepEqual({ ...R.view(0, 30, 0) }, { min: 0, max: 180 });
  assert.deepEqual({ ...R.view(0, 30, 7200) }, { min: 0, max: 180 });
  assert.deepEqual({ ...R.view(7170, 7200, 7200) }, { min: 7020, max: 7200 });
  assert.deepEqual({ ...R.view(0, 15, 15) }, { min: 0, max: 15 });
  assert.deepEqual({ ...R.view(40, 70, 100) }, { min: 0, max: 100 });
});

test('view: つまみが端に触れていなければ、表示範囲は変わらない', () => {
  const current = { min: 1000, max: 1180 };
  for (const [s, e] of [[1001, 1030], [1080, 1110], [1150, 1179]]) {
    assert.deepEqual({ ...R.view(s, e, 7200, current) }, current, `${s}-${e}`);
  }
});

test('view: 0 秒と上限の端は、触れていても変わらない', () => {
  assert.deepEqual({ ...R.view(0, 30, 7200, { min: 0, max: 180 }) }, { min: 0, max: 180 });
  assert.deepEqual({ ...R.view(7170, 7200, 7200, { min: 7020, max: 7200 }) }, { min: 7020, max: 7200 });
  assert.deepEqual({ ...R.view(0, 15, 15, { min: 0, max: 15 }) }, { min: 0, max: 15 });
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
  assert.deepEqual({ ...back }, { min: 0, max: 180 });
});

test('view: 終了が動画の長さを超えていても範囲に入る', () => {
  for (const [s, e, d] of [[90, 130, 100], [0, 30, 15], [7190, 7230, 7200], [200, 230, 100]]) {
    checkView(R.view(s, e, d), s, e, d);
    checkView(R.view(s, e, d, { min: 0, max: Math.min(d, 180) }), s, e, d);
  }
});

test('format', () => {
  assert.equal(R.format(0), '0:00');
  assert.equal(R.format(59), '0:59');
  assert.equal(R.format(80), '1:20');
  assert.equal(R.format(3600), '1:00:00');
  assert.equal(R.format(3723), '1:02:03');
});

test('initialView: 0〜180 秒。分かっている長さが短ければ、そこまで', () => {
  for (const [duration, max] of [[0, 180], [15, 15], [180, 180], [7200, 180]]) {
    assert.deepEqual({ ...R.initialView(duration) }, { min: 0, max }, `initialView(${duration})`);
  }
});
