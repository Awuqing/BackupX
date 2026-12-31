// Docusaurus 和 html-webpack-plugin 仍通过 require 调用异步 minify。
exports.minify = async (html, options) => {
  const {minify} = await import('html-minifier');
  return minify(html, options);
};
