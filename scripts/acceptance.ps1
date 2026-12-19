#Requires -Version 7
# 仓库级验收：依次运行根模块与 desktop/ 独立子模块的全部测试。
# 由 .dfs.toml 的 [tests] acceptance_command 调用：dfs-cli run --acceptance
# 背景：dfs-cli 只在 git 根目录执行单条 go test，无法覆盖嵌套 Go 模块（已向上游反馈）。
$ErrorActionPreference = 'Continue'
Set-StrictMode -Version Latest

$root = Split-Path -Parent $PSScriptRoot
$modules = @(
    @{ Name = 'root'; Dir = $root },
    @{ Name = 'desktop'; Dir = (Join-Path $root 'desktop') }
)

$failed = $false
foreach ($m in $modules) {
    Write-Output "== [$($m.Name)] go test -count=1 ./..."
    $lines = @(& go -C $m.Dir test -count=1 ./... 2>&1 | ForEach-Object { "$_" })
    $code = $LASTEXITCODE
    # 过滤无测试文件的包行，避免 dfs-cli 通用空跑检测误判；真实空跑由下方 ok 行计数兜底。
    $lines | Where-Object { $_ -notmatch '\[no test files\]' } | Write-Output
    $okCount = @($lines | Where-Object { $_ -match '^ok\s' }).Count
    if ($code -ne 0) {
        Write-Output "FAIL: [$($m.Name)] go test exited $code"
        $failed = $true
    } elseif ($okCount -eq 0) {
        Write-Output "FAIL: [$($m.Name)] zero test packages executed"
        $failed = $true
    }
}
if ($failed) { exit 1 }
Write-Output "acceptance: root + desktop modules passed"
