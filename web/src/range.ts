// 範囲スライダーの計算。画面にも YouTube にも触れない。

const MAX_CLIP = 60; // internal/server の maxClipSeconds と同じ値（最終判断はサーバー側）
const DEFAULT_CLIP = 30;
const VIEW = 120; // 下の段に表示する最大の幅（秒）

export type View = { min: number; max: number };

export function moveStart(value: number, end: number): number {
  return Math.max(0, Math.min(Math.max(value, end - MAX_CLIP), end - 1));
}

export function moveEnd(value: number, start: number): number {
  return Math.min(Math.max(value, start + 1), start + MAX_CLIP);
}

export function isValid(start: number, end: number): boolean {
  const len = end - start;
  return Number.isInteger(start) && Number.isInteger(end) && start >= 0 && len >= 1 && len <= MAX_CLIP;
}

/** 読めた区間が正しくない理由。正しければ空文字。空欄と読めない値の理由は画面側で決める。 */
export function problem(start: number, end: number): string {
  return isValid(start, end) ? '' : '1〜60秒にしてください';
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

/** 動画全体を示す上の段を出すか。下の段に動画全体が収まるなら要らない。 */
export function hasOverview(duration: number): boolean {
  return duration > VIEW;
}

/** 上の段が表す全体の終わり。表示範囲が動画の長さを超えている間も、枠がはみ出さないようにする。 */
export function overviewEnd(duration: number, view: View): number {
  return Math.max(duration, view.max);
}

/** 上の段の枠を動かす。hasOverview な長さだけを渡す。 */
export function moveView(
  min: number, start: number, end: number, duration: number,
): { view: View; start: number; end: number } {
  const at = Math.max(0, Math.min(min, duration - VIEW));
  const length = end - start;
  // 前後どちらにも調整できるように、長さを保って枠の中央に置く
  const newStart = at + Math.floor((VIEW - length) / 2);
  return { view: { min: at, max: at + VIEW }, start: newStart, end: newStart + length };
}
