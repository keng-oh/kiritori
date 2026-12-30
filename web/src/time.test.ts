// 時間の表記の読み書き。受け付ける形は、サーバー（internal/server/timestamp_test.go）と同じ例で確かめる。
import { expect, test } from 'vitest';
import { formatTime, parseTime } from './time';
import raw from './timestamps.json?raw';

const cases: { input: string; seconds: number | null }[] = JSON.parse(raw);

test('共通の例がそろっている', () => {
  expect(cases.filter((c) => c.seconds !== null).length).toBeGreaterThan(20);
  expect(cases.filter((c) => c.seconds === null).length).toBeGreaterThan(30);
});

test.each(cases)('parseTime($input) は $seconds（null は NaN）', ({ input, seconds }) => {
  expect(parseTime(input)).toBe(seconds ?? NaN);
});

test.each([
  [0, '0:00'],
  [45, '0:45'],
  [59, '0:59'],
  [60, '1:00'],
  [80, '1:20'],
  [3599, '59:59'],
  [3600, '1:00:00'],
  [3723, '1:02:03'],
  [4892, '1:21:32'],
])('formatTime(%d) は %s で、読み直すと同じ秒になる', (sec, want) => {
  expect(formatTime(sec)).toBe(want);
  expect(parseTime(want)).toBe(sec);
});
