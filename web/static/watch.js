(function () {
  var el = document.getElementById('player');
  var cfg = {
    id: el.dataset.videoId,
    start: Number(el.dataset.start),
    end: Number(el.dataset.end),
  };
  // el は YT.Player が iframe に置き換えるので、先に読んでおく
  var viewURL = '/c/' + el.dataset.clipId + '/view';
  var viewSent = false;
  function onStateChange(e) {
    if (viewSent || e.data !== YT.PlayerState.PLAYING) return;
    viewSent = true;
    // 失敗しても再生の邪魔をせず、再送もしない
    fetch(viewURL, { method: 'POST', keepalive: true }).catch(function () {});
  }
  window.onYouTubeIframeAPIReady = function () {
    new YT.Player('player', {
      host: 'https://www.youtube-nocookie.com',
      videoId: cfg.id,
      playerVars: { start: cfg.start, end: cfg.end, rel: 0, playsinline: 1 },
      events: { onStateChange: onStateChange },
    });
  };
  var s = document.createElement('script');
  s.src = 'https://www.youtube.com/iframe_api';
  document.head.appendChild(s);
})();
