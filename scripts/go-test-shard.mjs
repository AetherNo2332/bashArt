import { spawnSync } from "node:child_process";
const shard = process.argv[2];
function capture(args) {
  const r = spawnSync("go", args, {
    encoding: "utf8",
    windowsHide: true,
    maxBuffer: 32 * 1024 * 1024,
  });
  if (r.status !== 0) throw new Error("Go package/test discovery failed");
  return r.stdout.trim().split(/\r?\n/);
}
// internal/app 已删除（step 18），原 app 测试整体迁入 cmd/server/bootstrap。
// 分片改为对该包的测试名取模切分；rest 必须排除它，否则整包会被跑两遍。
const SHARD_PACKAGE = "./cmd/server/bootstrap";
const SHARD_PACKAGE_IMPORT = "yingce/backend/cmd/server/bootstrap";
const SHARD_COUNT = 4;
// Windows CreateProcess 单参数上限约 32,767 字符。全部测试名拼进一个 -run
// 正则约 30,000 字符，余量不足以吸收新增测试，因此按批执行。
const BATCH_SIZE = 250;
const TEST_NAME = /^(Test|Example|Fuzz)[A-Za-z0-9_]*$/;
function listTestNames() {
  const raw = capture(["test", "-list", ".*", SHARD_PACKAGE]);
  const names = raw.filter((n) => TEST_NAME.test(n));
  // 不在分片内的名字不会由任何分区执行；静默丢弃会让覆盖出现无声缺口。
  const discarded = raw.filter((n) => n && !TEST_NAME.test(n));
  if (discarded.length)
    throw new Error(
      "Unpartitionable test names in " + SHARD_PACKAGE + ": " + discarded.join(", "),
    );
  if (!names.length) throw new Error("No tests discovered in " + SHARD_PACKAGE);
  const unique = [...new Set(names)];
  if (unique.length !== names.length)
    throw new Error("Duplicate test names in " + SHARD_PACKAGE);
  return unique.sort();
}
try {
  if (shard === "rest") {
    const packages = capture(["list", "./..."]).filter(
      (p) => p !== SHARD_PACKAGE_IMPORT,
    );
    if (!packages.length) throw new Error("No backend packages");
    const r = spawnSync(
      "go",
      ["test", "-json", "-count=1", "-timeout=20m", ...packages],
      { stdio: "inherit", windowsHide: true },
    );
    process.exitCode = r.status ?? 1;
  } else {
    const index = Number(shard);
    if (![1, 2, 3, 4].includes(index)) throw new Error("invalid app shard");
    const names = listTestNames().filter(
      (_, i) => i % SHARD_COUNT === index - 1,
    );
    if (!names.length) throw new Error("Empty app test shard");
    // 同一包的多批调用复用构建缓存，第 2 批起不再重新编译。
    for (let offset = 0; offset < names.length; offset += BATCH_SIZE) {
      const batch = names.slice(offset, offset + BATCH_SIZE);
      const r = spawnSync(
        "go",
        [
          "test",
          "-json",
          "-count=1",
          "-timeout=20m",
          "-run",
          `^(${batch.join("|")})$`,
          SHARD_PACKAGE,
        ],
        { stdio: "inherit", windowsHide: true },
      );
      if (r.status !== 0) {
        process.exitCode = r.status ?? 1;
        break;
      }
    }
    process.exitCode ??= 0;
  }
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}
