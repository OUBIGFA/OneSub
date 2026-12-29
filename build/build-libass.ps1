param([string]$OutputDir)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
if (-not $OutputDir) { $OutputDir = Join-Path $root 'build/output/libass-directwrite' }

$meson = Join-Path $root '.local/toolchains/meson-venv/Scripts/meson.exe'
if (-not (Test-Path -LiteralPath $meson)) {
    python -m venv (Join-Path $root '.local/toolchains/meson-venv')
    if ($LASTEXITCODE -ne 0) { throw 'Meson venv creation failed' }
    & (Join-Path $root '.local/toolchains/meson-venv/Scripts/python.exe') -m pip install --disable-pip-version-check --quiet meson
    if ($LASTEXITCODE -ne 0) { throw 'Meson install failed' }
}

if (-not (Get-Command cl.exe -ErrorAction SilentlyContinue)) {
    $vcvars = Get-ChildItem -Path (Join-Path $env:ProgramFiles 'Microsoft Visual Studio/*/*/VC/Auxiliary/Build/vcvars64.bat') -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if (-not $vcvars) { throw 'Visual Studio x64 C++ build tools are required.' }
    $environment = & cmd.exe /c ('"' + $vcvars.FullName + '" >nul && set')
    if ($LASTEXITCODE -ne 0) { throw 'C++ build environment initialization failed.' }
    foreach ($entry in $environment) {
        if ($entry -match '^([^=]+)=(.*)$') { Set-Item -LiteralPath ('Env:' + $Matches[1]) -Value $Matches[2] }
    }
}

$ninja = Get-Command ninja.exe -ErrorAction SilentlyContinue
if (-not $ninja) {
    $vsNinja = Get-ChildItem -Path (Join-Path $env:ProgramFiles 'Microsoft Visual Studio/*/*/Common7/IDE/CommonExtensions/Microsoft/CMake/Ninja/ninja.exe') -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | Select-Object -First 1
    if (-not $vsNinja) { throw 'Ninja build tool is required.' }
    $env:PATH = "$($vsNinja.DirectoryName);$env:PATH"
}
$env:PATH = "$(Split-Path $meson -Parent);$env:PATH"

$tarball = Join-Path $root '.local/downloads/libass-sources/libass-0.17.5.tar.xz'
if (-not (Test-Path -LiteralPath $tarball)) { throw "Missing pinned libass tarball: $tarball" }

$work = Join-Path $root '.local/libass-build'
$src = Join-Path $work 'libass-0.17.5'
if (-not (Test-Path -LiteralPath $src)) {
    New-Item -ItemType Directory -Force -Path $work | Out-Null
    & tar -xf $tarball -C $work
    if ($LASTEXITCODE -ne 0) { throw 'Failed to unpack libass source archive' }
}
New-Item -ItemType Directory -Force -Path (Join-Path $src 'subprojects') | Out-Null

Push-Location $src
try {
    foreach ($pkg in @('freetype2', 'fribidi', 'harfbuzz', 'libunibreak')) {
        $wrap = Join-Path $src "subprojects/$pkg.wrap"
        if (-not (Test-Path -LiteralPath $wrap)) {
            & $meson wrap install $pkg
            if ($LASTEXITCODE -ne 0) { throw "Meson wrap install failed for $pkg" }
        }
    }
    $builddir = Join-Path $src 'builddir'
    $setupArgs = @(
        '--buildtype=release',
        '-Ddefault_library=shared',
        '-Dfontconfig=disabled',
        '-Ddirectwrite=enabled',
        '-Dasm=disabled',
        '-Dlibunibreak=enabled',
        '-Dtest=disabled',
        '-Dcompare=disabled',
        '-Dprofile=disabled',
        '-Dfuzz=disabled',
        '-Dcheckasm=disabled',
        '-Dfreetype2:default_library=static',
        '-Dfreetype2:harfbuzz=disabled',
        '-Dfreetype2:bzip2=disabled',
        '-Dfreetype2:brotli=disabled',
        '-Dfreetype2:png=disabled',
        '-Dfreetype2:zlib=internal',
        '-Dharfbuzz:default_library=static',
        '-Dharfbuzz:tests=disabled',
        '-Dharfbuzz:docs=disabled',
        '-Dharfbuzz:utilities=disabled',
        '-Dharfbuzz:cairo=disabled',
        '-Dharfbuzz:gobject=disabled',
        '-Dharfbuzz:glib=disabled',
        '-Dharfbuzz:freetype=disabled',
        '-Dharfbuzz:icu=disabled',
        '-Dharfbuzz:graphite=disabled',
        '-Dharfbuzz:graphite2=disabled',
        '-Dharfbuzz:gdi=disabled',
        '-Dharfbuzz:directwrite=disabled',
        '-Dlibunibreak:default_library=static',
        '-Dfribidi:default_library=shared',
        '-Dfribidi:docs=false',
        '-Dfribidi:tests=false',
        '-Dfribidi:bin=false'
    )
    if (Test-Path -LiteralPath (Join-Path $builddir 'build.ninja')) {
        & $meson setup $builddir --reconfigure @setupArgs
    } else {
        & $meson setup $builddir @setupArgs
    }
    if ($LASTEXITCODE -ne 0) { throw 'Meson setup for libass failed' }
    & $meson compile -C $builddir
    if ($LASTEXITCODE -ne 0) { throw 'Meson compile for libass failed' }

    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
    $assDll = Get-ChildItem -Path (Join-Path $builddir 'libass') -Filter '*ass*.dll' | Select-Object -First 1
    $fribidiDll = Get-ChildItem -Path $builddir -Recurse -Filter '*fribidi*.dll' | Select-Object -First 1
    if (-not $assDll -or -not $fribidiDll) { throw 'Expected libass and fribidi DLL outputs were not produced' }
    Copy-Item -LiteralPath $assDll.FullName -Destination (Join-Path $OutputDir 'libass-9.dll') -Force
    Copy-Item -LiteralPath $fribidiDll.FullName -Destination (Join-Path $OutputDir $fribidiDll.Name) -Force
    Write-Output "Built libass DirectWrite DLL: $(Join-Path $OutputDir 'libass-9.dll') ($($assDll.Length) bytes)"
    Write-Output "Built fribidi LGPL DLL: $(Join-Path $OutputDir $fribidiDll.Name) ($($fribidiDll.Length) bytes)"
} finally {
    Pop-Location
}
