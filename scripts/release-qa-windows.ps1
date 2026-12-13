$ErrorActionPreference = 'Stop'
$dir = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))
$env:BASHY_HOME = Join-Path $dir '.bashy'
try {
    $installer = Join-Path $dir 'install.ps1'
    Invoke-WebRequest -UseBasicParsing https://dhnt.io/install.ps1 -OutFile $installer
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $installer -Version $tag -Dir $dir
    if ($LASTEXITCODE) { throw "installer failed ($LASTEXITCODE)" }
    $bin = Join-Path $dir 'bashy.exe'
    $version = & $bin --version
    if ($LASTEXITCODE -or (($version -join ' ') -notlike "*$($tag.TrimStart('v') -replace '-dev$','')*")) { throw 'version mismatch' }
    $result = & $bin -c 'echo $((6*7))'
    if ($LASTEXITCODE -or $result -ne '42') { throw 'runtime smoke failed' }
    & $bin src fetch bashy
    if ($LASTEXITCODE) { throw 'src fetch failed' }
    $checkout = & $bin src path bashy
    if ($LASTEXITCODE) { throw 'cannot resolve source checkout' }
    Push-Location $checkout
    try {
        $source = & $bin git rev-parse HEAD
        if ($LASTEXITCODE -or $source -ne $commit) { throw 'source mismatch' }
        & $bin dag qa "BASHY_TEST_VERSION=$tag"
        if ($LASTEXITCODE) { throw 'dag qa failed' }
    } finally { Pop-Location }
} finally { Remove-Item -Recurse -Force $dir }
