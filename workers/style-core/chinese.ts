import OpenCC from 'opencc-js';

// Normalize regional glyph variants without replacing regional vocabulary.
// Keep existing traditional distinctions (for example 發/髮) on the way to
// traditional; simplifying first would discard useful source information.
const fromHK = OpenCC.Converter({ from: 'hk', to: 't' });
const fromTW = OpenCC.Converter({ from: 'tw', to: 't' });
const toSimplified = OpenCC.Converter({ from: 't', to: 'cn' });
const toTraditional = OpenCC.Converter({ from: 'cn', to: 't' });
const markup = /(<[^>\r\n]+>|\{\\[^}]*\}|\\[Nnh]|&(?:#\d+|#x[\da-fA-F]+|[A-Za-z][A-Za-z\d]+);)/g;

export function convertChinese(input: { direction: string; texts: unknown[] }): string[] {
  if (!input || !['simplified', 'traditional'].includes(input.direction) || !Array.isArray(input.texts) || input.texts.some(text => typeof text !== 'string')) {
    throw new Error('E_CHINESE_INPUT');
  }
  const convert = input.direction === 'simplified' ? toSimplified : toTraditional;
  // Capturing split keeps style/font attributes and ASS escapes byte-for-byte.
  return (input.texts as string[]).map(text => text.split(markup).map((run, index) => index % 2 ? run : convert(fromTW(fromHK(run)))).join(''));
}
