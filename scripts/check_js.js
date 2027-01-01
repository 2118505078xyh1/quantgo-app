// 前端 JS 语法检查：把 <script> 内联代码用 new Function 编译一遍。
const fs = require('fs');
const files = ['docs/public.html', 'docs/index.html'];
let bad = 0;
for (const f of files) {
  if (!fs.existsSync(f)) continue;
  const h = fs.readFileSync(f, 'utf8');
  for (const m of h.matchAll(/<script(?: src="([^"]+)")?>([\s\S]*?)<\/script>/g)) {
    if (!m[2].trim()) continue;
    try {
      new Function(m[2]);
    } catch (e) {
      console.error(f + ': ' + e.message);
      bad++;
    }
  }
  console.log(f + ' JS OK');
}
process.exit(bad ? 1 : 0);
