const assert = require('node:assert/strict');
const {createRequire} = require('node:module');
const {test} = require('node:test');

for (const caller of ['@docusaurus/bundler', 'html-webpack-plugin']) {
  test(`${caller} can minify HTML without removing hydration comments`, async () => {
    const load = createRequire(require.resolve(caller));
    const {minify} = load('html-minifier-terser');
    const result = await minify('<p>a<!-- -->b</p><script>let n = 1;</script>', {
      removeComments: false,
      minifyJS: true,
    });
    assert.match(result, /a<!-- -->b/);
    assert.match(result, /let n=1/);
  });
}

test('Cheerio can select nested elements with domutils v4', () => {
  const $ = require('cheerio').load('<article><h2>BackupX</h2></article>');
  assert.equal($('article > h2').text(), 'BackupX');
});

test('webpack can still render build errors', () => {
  const PrettyError = require('pretty-error');
  assert.match(new PrettyError().render(new Error('example failure')), /example failure/);
});
