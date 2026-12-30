// 秒と「1:21:32」の形の変換。受け付ける形は internal/server/timestamp.go とそろえる。

// 秒 / 分:秒 / 時:分:秒。「:」の後を2桁に限るのは、1:50 を打つ途中の 1:5 を読まないため。
// 先頭を5桁までにするのは、DB の列(32ビット整数)に入らない値を作らないため
const FORM = /^\d{1,5}(:[0-5]\d){0,2}$/;

/** 読めなければ NaN。全角の数字とコロンは半角と同じに読む。 */
export function parseTime(s: string): number {
  const half = s.trim().replace(/[０-：]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0));
  if (!FORM.test(half)) return NaN;
  return half.split(':').reduce((sec, part) => sec * 60 + Number(part), 0);
}

/** 80 -> "1:20"、3723 -> "1:02:03" */
export function formatTime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor(sec / 60) % 60;
  const two = (n: number) => String(n).padStart(2, '0');
  return (h ? `${h}:${two(m)}` : String(m)) + `:${two(sec % 60)}`;
}
