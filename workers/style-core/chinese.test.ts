import { expect, test } from 'bun:test';
import { convertChinese } from './chinese';

test('OpenCC normalizes mixed text and regional variants in both directions', () => {
  expect(convertChinese({ direction: 'simplified', texts: ['這是简體與繁体混合，臺灣裏面的軟體。', '發展與頭髮，乾燥的幹部。'] })).toEqual(['这是简体与繁体混合，台湾里面的软体。', '发展与头发，干燥的干部。']);
  expect(convertChinese({ direction: 'traditional', texts: ['这是简體与繁体混合。', '发展与头发，乾燥的幹部。'] })).toEqual(['這是簡體與繁體混合。', '發展與頭髮，乾燥的幹部。']);
});

test('conversion preserves subtitle tags, font names, line breaks and Latin text', () => {
  const text = '{\\fn微軟正黑體}這是<b title="繁體">繁體</b>\\NEnglish 123，日本語 &amp; test';
  expect(convertChinese({ direction: 'simplified', texts: [text] })).toEqual(['{\\fn微軟正黑體}这是<b title="繁體">繁体</b>\\NEnglish 123，日本语 &amp; test']);
  expect(() => convertChinese({ direction: 'invalid', texts: ['字'] })).toThrow();
  expect(() => convertChinese({ direction: 'simplified', texts: [3] })).toThrow();
});
