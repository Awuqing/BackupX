// css-select 和 cheerio-select 仍从 domutils 读取 v4 已移到 domhandler 的类型判断。
export * from 'domutils-v4';
export {hasChildren, isCDATA, isComment, isDocument, isTag, isText} from 'domhandler';
