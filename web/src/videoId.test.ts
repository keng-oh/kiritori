// internal/youtube の ParseVideoID と同じ URL の例で確かめる（最終判断はサーバー側）。
import { expect, test } from 'vitest';
import { parseVideoId } from './videoId';

const id = 'dQw4w9WgXcQ';

test.each([
  id,
  `https://www.youtube.com/watch?v=${id}`,
  `https://www.youtube.com/watch?v=${id}&t=30s`,
  `https://youtu.be/${id}?t=5`,
  `https://m.youtube.com/watch?v=${id}`,
  `https://www.youtube.com/embed/${id}`,
  `https://www.youtube.com/shorts/${id}`,
  `https://www.youtube.com/live/${id}?feature=share`,
  ` https://youtu.be/${id} `,
  `http://youtube.com/watch?v=${id}`,
  `https://music.youtube.com/watch?v=${id}`,
  `https://www.youtube-nocookie.com/embed/${id}`,
])('%s から ID を取り出す', (s) => {
  expect(parseVideoId(s)).toBe(id);
});

test.each([
  '',
  'hello',
  `https://example.com/watch?v=${id}`,
  'https://www.youtube.com/watch?v=short',
  'https://www.youtube.com/',
  'https://www.youtube.com/embed/',
  `ftp://youtu.be/${id}`,
  `ftp://www.youtube.com/watch?v=${id}`,
  `javascript://youtu.be/${id}`,
  `youtu.be/${id}`,
])('%s は受け付けない', (s) => {
  expect(parseVideoId(s)).toBeNull();
});
