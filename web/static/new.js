(function () {
  var $ = function (id) { return document.getElementById(id); };
  var player = null, currentId = null, apiReady = false;
  var duration = 0;      // 動画の長さ（秒）。0 は不明
  var auto = false;      // 自動で入れた 0 と 30 がまだ触られていない
  var range = null;      // スライダーに表示している範囲。一度も正しい区間になっていなければ null
  var rangeDuration = 0; // range を決めたときの duration
  var startSlider = $('start-slider'), endSlider = $('end-slider');

  // internal/youtube.ParseVideoID と同じ規則（最終判断はサーバー側）
  function parseId(s) {
    s = s.trim();
    if (/^[A-Za-z0-9_-]{11}$/.test(s)) return s;
    try {
      var u = new URL(s), h = u.hostname.replace(/^www\./, ''), id = '';
      if (h === 'youtu.be') id = u.pathname.slice(1);
      else if (/^(m\.|music\.)?youtube\.com$|^youtube-nocookie\.com$/.test(h)) {
        if (u.pathname === '/watch') id = u.searchParams.get('v') || '';
        else { var m = u.pathname.match(/^\/(embed|shorts|live)\/([^/]+)/); if (m) id = m[2]; }
      }
      return /^[A-Za-z0-9_-]{11}$/.test(id) ? id : null;
    } catch (e) { return null; }
  }

  // 値の元は数値の入力欄。空欄は NaN にする（Number('') は 0 になるため）
  function num(id) {
    var v = $(id).value;
    return v === '' ? NaN : Number(v);
  }

  function addText(parent, tag, className, text) {
    var el = document.createElement(tag);
    el.className = className;
    el.textContent = text;
    parent.appendChild(el);
  }

  function showLength(start, end, problem) {
    var box = $('length');
    box.textContent = '';
    if (currentId === null && $('start').value === '' && $('end').value === '') return;
    box.appendChild(document.createTextNode('切り抜きの長さ: '));
    if (Number.isInteger(start) && Number.isInteger(end) && start >= 0) {
      addText(box, 'span', 'seconds', (end - start) + '秒');
    } else {
      box.appendChild(document.createTextNode('-'));
    }
    if (problem) addText(box, 'span', 'error', '（' + problem + '）');
    if (duration && end > duration) addText(box, 'span', 'error', '（動画の長さを超えています）');
  }

  function drawSlider(start, end, shown) {
    [[startSlider, start], [endSlider, end]].forEach(function (pair) {
      var slider = pair[0];
      slider.min = shown.min;
      slider.max = shown.max;
      slider.value = pair[1];
      slider.setAttribute('aria-valuetext', ClipRange.format(pair[1]));
    });
    var width = shown.max - shown.min;
    var ratio = function (v) { return Math.max(0, Math.min(1, (v - shown.min) / width)); };
    $('slider').style.setProperty('--from', ratio(start));
    $('slider').style.setProperty('--to', ratio(end));
    // つまみが右端で重なっても開始側をつかめるようにする
    startSlider.classList.toggle('front', start > (shown.min + shown.max) / 2);
    $('view-min').textContent = ClipRange.format(shown.min);
    $('view-max').textContent = ClipRange.format(shown.max);
  }

  // 入力欄の値に表示を合わせる。recenter なら必要に応じて表示範囲を取り直す。
  function sync(recenter) {
    var start = num('start'), end = num('end');
    var problem = ClipRange.problem(start, end);
    showLength(start, end, problem);
    startSlider.disabled = endSlider.disabled = problem !== '';
    if (problem) {
      // 位置と表示範囲はそのまま。まだ一度も正しくなければ両端に置く
      if (!range) {
        var max = Math.min(duration || 180, 180);
        drawSlider(0, max, { min: 0, max: max });
      }
      return;
    }
    if (recenter) {
      range = ClipRange.view(start, end, duration, duration === rangeDuration ? range : null);
      rangeDuration = duration;
    }
    drawSlider(start, end, range);
  }

  function readDuration() {
    var d = Math.floor(player.getDuration());
    // 0 はまだ分からないだけ（プレビューで読み直した直後など）なので、前の値を保つ
    if (!d || d === duration) return;
    duration = d;
    if (auto) $('end').value = ClipRange.endFor(0, duration);
    sync(true);
  }

  function loadVideo() {
    var id = parseId($('url').value);
    if (!id || id === currentId || !apiReady) return;
    currentId = id;
    duration = 0;
    if ($('start').value === '' && $('end').value === '') auto = true;
    if (auto) {
      $('start').value = 0;
      $('end').value = ClipRange.endFor(0, 0);
    }
    $('player-wrap').hidden = false;
    document.querySelectorAll('[data-needs-player]').forEach(function (el) { el.hidden = false; });
    sync(true);
    if (player) player.loadVideoById(id);
    else player = new YT.Player('player', {
      host: 'https://www.youtube-nocookie.com',
      videoId: id,
      playerVars: { rel: 0, playsinline: 1 },
      events: { onReady: readDuration, onStateChange: readDuration },
    });
  }

  function edited() {
    auto = false;
    sync(true);
  }

  function seekBy(sec) {
    if (player && player.seekTo) player.seekTo(Math.max(0, player.getCurrentTime() + sec), true);
  }

  window.onYouTubeIframeAPIReady = function () { apiReady = true; loadVideo(); };
  var s = document.createElement('script');
  s.src = 'https://www.youtube.com/iframe_api';
  document.head.appendChild(s);

  $('url').addEventListener('input', loadVideo);
  $('url').addEventListener('change', loadVideo);
  $('start').addEventListener('input', edited);
  $('end').addEventListener('input', edited);
  startSlider.addEventListener('input', function () {
    $('start').value = ClipRange.moveStart(Number(startSlider.value), num('end'));
    auto = false;
    sync(false);
  });
  endSlider.addEventListener('input', function () {
    $('end').value = ClipRange.moveEnd(Number(endSlider.value), num('start'));
    auto = false;
    sync(false);
  });
  // 表示範囲はつまみを離したときだけ取り直す（動かしている最中はしない）
  startSlider.addEventListener('change', function () { sync(true); });
  endSlider.addEventListener('change', function () { sync(true); });
  $('set-start').addEventListener('click', function () {
    if (!player || !player.getCurrentTime) return;
    var start = ClipRange.startAt(player.getCurrentTime(), duration);
    $('start').value = start;
    if (!ClipRange.isValid(start, num('end'))) $('end').value = ClipRange.endFor(start, duration);
    edited();
  });
  $('set-end').addEventListener('click', function () {
    if (!player || !player.getCurrentTime) return;
    var end = ClipRange.endAt(player.getCurrentTime(), duration);
    $('end').value = end;
    if (!ClipRange.isValid(num('start'), end)) $('start').value = ClipRange.startFor(end);
    edited();
  });
  $('back5').addEventListener('click', function () { seekBy(-5); });
  $('forward5').addEventListener('click', function () { seekBy(5); });
  $('play').addEventListener('click', function () {
    if (!player || !player.getPlayerState) return;
    if (player.getPlayerState() === YT.PlayerState.PLAYING) player.pauseVideo();
    else player.playVideo();
  });
  $('preview').addEventListener('click', function () {
    var st = Number($('start').value), en = Number($('end').value);
    if (!player || isNaN(st) || isNaN(en) || en <= st) return;
    player.loadVideoById({ videoId: currentId, startSeconds: st, endSeconds: en });
  });
  sync(true);
})();
