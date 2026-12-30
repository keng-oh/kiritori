// 範囲スライダーの計算。画面にも YouTube にも触れない。

const MAX_CLIP = 60; // internal/server の maxClipSeconds と同じ値（最終判断はサーバー側）
const DEFAULT_CLIP = 30;
const VIEW = 180; // スライダーに表示する最大の幅（秒）

export type View = { min: number; max: number };

export function moveStart(value: number, end: number): number {
  return Math.max(0, Math.min(Math.max(value, end - MAX_CLIP), end - 1));
}

export function moveEnd(value: number, start: number): number {
  return Math.min(Math.max(value, start + 1), start + MAX_CLIP);
}

/** 区間が正しくない理由。正しければ空文字。 */
export function problem(start: number, end: number): string {
  if (isNaN(start) || isNaN(end)) return '開始と終了を入力してください';
  if (!Number.isInteger(start) || !Number.isInteger(end) || start < 0) return '開始と終了は0以上の整数にしてください';
  const len = end - start;
  if (len < 1 || len > MAX_CLIP) return '1〜60秒にしてください';
  return '';
}

export function isValid(start: number, end: number): boolean {
  return problem(start, end) === '';
}

// duration は動画の長さ（秒）。0 は不明。
export function startAt(current: number, duration: number): number {
  let s = Math.floor(current);
  if (duration) s = Math.min(s, duration - 1);
  return Math.max(0, s);
}

export function endAt(current: number, duration: number): number {
  let e = Math.ceil(current);
  if (duration) e = Math.min(e, duration);
  return Math.max(1, e);
}

export function endFor(start: number, duration: number): number {
  let e = start + DEFAULT_CLIP;
  if (duration) e = Math.min(e, duration);
  return Math.max(e, start + 1);
}

export function startFor(end: number): number {
  return Math.max(0, end - DEFAULT_CLIP);
}

/** まだ一度も正しい区間になっていないときの表示範囲 */
export function initialView(duration: number): View {
  return { min: 0, max: Math.min(duration || VIEW, VIEW) };
}

/** スライダーに表示する範囲。isValid な区間だけを渡す。 */
export function view(start: number, end: number, duration: number, current?: View | null): View {
  const limit = duration ? Math.max(duration, end) : Infinity;
  if (
    current &&
    (start > current.min || (start === current.min && start === 0)) &&
    (end < current.max || (end === current.max && end === limit))
  ) {
    return current;
  }
  const width = Math.min(VIEW, limit);
  const centered = Math.floor((start + end - width) / 2);
  const min = Math.max(0, Math.min(centered, limit - width));
  return { min, max: min + width };
}

/** 80 -> "1:20"、3723 -> "1:02:03" */
export function format(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor(sec / 60) % 60;
  const two = (n: number) => String(n).padStart(2, '0');
  return (h ? `${h}:${two(m)}` : String(m)) + `:${two(sec % 60)}`;
}
