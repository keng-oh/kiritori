const ID = /^[A-Za-z0-9_-]{11}$/;

// internal/youtube.ParseVideoID と同じ規則（最終判断はサーバー側）
export function parseVideoId(s: string): string | null {
  s = s.trim();
  if (ID.test(s)) return s;
  let u: URL;
  try {
    u = new URL(s);
  } catch {
    return null;
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return null;
  const host = u.hostname.replace(/^www\./, '');
  let id = '';
  if (host === 'youtu.be') {
    id = u.pathname.slice(1);
  } else if (/^(m\.|music\.)?youtube\.com$|^youtube-nocookie\.com$/.test(host)) {
    if (u.pathname === '/watch') id = u.searchParams.get('v') ?? '';
    else id = u.pathname.match(/^\/(embed|shorts|live)\/([^/]+)/)?.[2] ?? '';
  }
  return ID.test(id) ? id : null;
}
