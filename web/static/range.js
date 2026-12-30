// 範囲スライダーの計算。画面にも YouTube にも触れない。
var ClipRange = (function () {
  var MAX_CLIP = 60;    // internal/server の maxClipSeconds と同じ値（最終判断はサーバー側）
  var DEFAULT_CLIP = 30;
  var VIEW = 180;       // スライダーに表示する最大の幅（秒）

  function moveStart(value, end) {
    return Math.max(0, Math.min(Math.max(value, end - MAX_CLIP), end - 1));
  }

  function moveEnd(value, start) {
    return Math.min(Math.max(value, start + 1), start + MAX_CLIP);
  }

  // 区間が正しくない理由。正しければ空文字。
  function problem(start, end) {
    if (isNaN(start) || isNaN(end)) return '開始と終了を入力してください';
    if (!Number.isInteger(start) || !Number.isInteger(end) || start < 0) return '開始と終了は0以上の整数にしてください';
    var len = end - start;
    if (len < 1 || len > MAX_CLIP) return '1〜60秒にしてください';
    return '';
  }

  function isValid(start, end) { return problem(start, end) === ''; }

  // duration は動画の長さ（秒）。0 は不明。
  function startAt(current, duration) {
    var s = Math.floor(current);
    if (duration) s = Math.min(s, duration - 1);
    return Math.max(0, s);
  }

  function endAt(current, duration) {
    var e = Math.ceil(current);
    if (duration) e = Math.min(e, duration);
    return Math.max(1, e);
  }

  function endFor(start, duration) {
    var e = start + DEFAULT_CLIP;
    if (duration) e = Math.min(e, duration);
    return Math.max(e, start + 1);
  }

  function startFor(end) { return Math.max(0, end - DEFAULT_CLIP); }

  // まだ一度も正しい区間になっていないときの表示範囲
  function initialView(duration) {
    return { min: 0, max: Math.min(duration || VIEW, VIEW) };
  }

  // スライダーに表示する範囲。isValid な区間だけを渡す。
  function view(start, end, duration, current) {
    var limit = duration ? Math.max(duration, end) : Infinity;
    if (current &&
        (start > current.min || (start === current.min && start === 0)) &&
        (end < current.max || (end === current.max && end === limit))) {
      return current;
    }
    var width = Math.min(VIEW, limit);
    var min = Math.floor((start + end - width) / 2);
    min = Math.max(0, Math.min(min, limit - width));
    return { min: min, max: min + width };
  }

  // 80 -> "1:20"、3723 -> "1:02:03"
  function format(sec) {
    var h = Math.floor(sec / 3600), m = Math.floor(sec / 60) % 60, s = sec % 60;
    var two = function (n) { return (n < 10 ? '0' : '') + n; };
    return (h ? h + ':' + two(m) : m) + ':' + two(s);
  }

  return {
    moveStart: moveStart, moveEnd: moveEnd, problem: problem, isValid: isValid,
    startAt: startAt, endAt: endAt, endFor: endFor, startFor: startFor,
    initialView: initialView, view: view, format: format,
  };
})();
