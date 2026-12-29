# Third-party notices

本文件记录 web 运行时直接使用的开源内容/代码的作者与许可。项目自身依赖的完整清单与准入记录见 `DEPENDENCIES.md`。

## ascii.rest — animated pieces

- Package: `ascii.rest@0.4.0`
- Project: https://github.com/bas3line/ascii · https://ascii.rest/
- Author: bas3line
- License: MIT
- Used by: `src/app/auth-scene/hooks/use-ascii-stage.ts` (lazy imports five pieces, rotated every 10 seconds in the login side-panel canvas with our own twinkling-star ambient fill):
  - `ascii.rest/pieces/galaxy` — https://ascii.rest/galaxy/
  - `ascii.rest/pieces/aurora` — https://ascii.rest/aurora/
  - `ascii.rest/pieces/jellyfish` — https://ascii.rest/jellyfish/
  - `ascii.rest/pieces/fireworks` — https://ascii.rest/fireworks/
  - `ascii.rest/pieces/starfield` — https://ascii.rest/starfield/

```
MIT License

Copyright (c) 2026 bas3line (https://github.com/bas3line)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
