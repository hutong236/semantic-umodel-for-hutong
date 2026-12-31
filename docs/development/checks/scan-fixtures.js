// 扫描 testdata/ 下的全部文件：出现凭据类键名或值模式即失败（退出码 1）。
// 从项目根目录执行：node docs/development/checks/scan-fixtures.js
// 约束：只写入 process.stdout；不访问网络、不引用绝对路径（相对本脚本位置解析）。
'use strict';
const fs = require('node:fs');
const path = require('node:path');

const DIR = path.resolve(__dirname, '..', '..', '..', 'testdata');
// 键名按不区分大小写匹配子串；值模式匹配认证头、JWT 与密钥块的常见形态
const PATTERNS = [
  ['authorization', /authorization/gi],
  ['cookie', /cookie/gi],
  ['bearer', /bearer\s/gi],
  ['basic-auth', /\bbasic\s+[a-z0-9+/=]{16,}/gi],
  ['access_token', /access_token/gi],
  ['refresh_token', /refresh_token/gi],
  ['auth_token', /auth_token/gi],
  ['api_key', /api[_-]?key/gi],
  ['client_secret', /client_secret/gi],
  ['private_key', /private[_-]?key/gi],
  ['password', /password/gi],
  ['passwd', /passwd/gi],
  ['pem-block', /-----BEGIN/gi],
  // 补充：无键名的 JWT 值（header 以 base64url 的 {" 即 eyJ 开头，后接 . 与 payload 段）与常见键名
  ['jwt', /eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}/g],
  ['secret', /secret/gi],
  ['x-api-key', /x-api-key/gi],
  ['session_id', /session_?id/gi],
];

const walk = (dir, base = dir) => fs.readdirSync(dir, { withFileTypes: true })
  .flatMap(e => e.isDirectory() ? walk(path.join(dir, e.name), base) : [path.relative(base, path.join(dir, e.name)).split(path.sep).join('/')]);

let files = 0;
const hits = [];
for (const rel of walk(DIR).sort()) {
  files++;
  const text = fs.readFileSync(path.join(DIR, rel), 'utf8');
  for (const [name, re] of PATTERNS) {
    for (const m of text.matchAll(re)) {
      const line = text.slice(0, m.index).split('\n').length;
      hits.push(`${rel}:${line}: ${name}`);
    }
  }
}
if (hits.length) {
  process.stderr.write('scan-fixtures: testdata/ 含凭据类模式，请脱敏后重新导出：\n' + hits.map(h => '  - ' + h).join('\n') + '\n');
  process.exit(1);
}
process.stdout.write(`Fixture credential scan: ${files} files, 0 hits\n`);
