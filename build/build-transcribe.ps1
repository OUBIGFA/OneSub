# Rebuild only the inference DLL for the registered CJK timestamp patch.
param([switch]$Force)
$ErrorActionPreference = 'Stop'
Import-Module (Join-Path $PSHOME 'Modules/Microsoft.PowerShell.Utility/Microsoft.PowerShell.Utility.psd1')
$root = Split-Path $PSScriptRoot -Parent
$pin = Get-Content -LiteralPath (Join-Path $root 'third_party/manifests/transcribe-cpp.json') -Raw -Encoding UTF8 | ConvertFrom-Json
function Same-File([string]$Path, $Spec) {
    (Test-Path -LiteralPath $Path) -and (Get-Item -LiteralPath $Path).Length -eq $Spec.bytes -and (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant() -eq $Spec.sha256
}
$patch = Join-Path $root $pin.patch.file
if ((Get-FileHash -LiteralPath $patch).Hash.ToLowerInvariant() -ne $pin.patch.sha256) { throw 'Transcribe patch hash differs' }
# Keep earlier verified sources and binaries available when the patch changes.
$patchId = $pin.patch.sha256.Substring(0, 12)
$build = Join-Path $root ".local/transcribe-build-0.6.0-$patchId"
$binary = Join-Path $build 'bin/Release/transcribe.dll'
if ($Force -or -not (Same-File $binary $pin.localBuild)) {
    $archive = Join-Path $root ('.local/downloads/transcribe-0.6.0/' + $pin.sourceArchive.file)
    if (-not (Same-File $archive $pin.sourceArchive)) { throw 'Provide the pinned transcribe.cpp source archive' }
    $sourceDir = "third_party/sources/transcribe-fcdf11ce-$patchId"
    $source = Join-Path $root $sourceDir
    if (-not (Test-Path -LiteralPath $source)) {
        New-Item -ItemType Directory -Path $source -Force | Out-Null
        & "$env:SystemRoot/System32/tar.exe" -xf $archive -C $source --strip-components=1
        if ($LASTEXITCODE -ne 0) { throw 'Transcribe source extraction failed' }
    }
    $textSource = Join-Path $source $pin.patch.sourceFile
    $hash = (Get-FileHash -LiteralPath $textSource).Hash.ToLowerInvariant()
    if ($hash -eq $pin.patch.originalSha256) {
        & git -C $root -c core.autocrlf=false apply "--directory=$sourceDir" -- $patch
        if ($LASTEXITCODE -ne 0) { throw 'Transcribe patch failed' }
    }
    if ((Get-FileHash -LiteralPath $textSource -Algorithm SHA256).Hash.ToLowerInvariant() -ne $pin.patch.patchedSha256) { throw 'Transcribe source differs from registered patch' }
    $cmake = Get-ChildItem -Path (Join-Path $env:ProgramFiles 'Microsoft Visual Studio/*/*/Common7/IDE/CommonExtensions/Microsoft/CMake/CMake/bin/cmake.exe') | Sort-Object FullName -Descending | Select-Object -First 1
    if (-not $cmake) { throw 'Visual Studio CMake is required' }
    # The DLL is pinned by SHA-256. Map __FILE__ and remove the wall-clock PE
    # timestamp so the same reviewed source can be rebuilt in another checkout.
    $flags = Join-Path $PSScriptRoot 'transcribe-flags.cmake'
    & $cmake.FullName -S $source -B $build -C $flags -G 'Visual Studio 18 2026' -A x64 -DTRANSCRIBE_BUILD_SHARED=ON -DTRANSCRIBE_BUILD_EXAMPLES=OFF -DTRANSCRIBE_BUILD_TESTS=OFF -DTRANSCRIBE_VULKAN=OFF -DTRANSCRIBE_CUDA=OFF -DTRANSCRIBE_USE_OPENMP=OFF -DGGML_BACKEND_DL=ON -DGGML_NATIVE=OFF -DGGML_CPU_ALL_VARIANTS=ON
    if ($LASTEXITCODE -ne 0) { throw 'Transcribe CMake configuration failed' }
    & $cmake.FullName --build $build --config Release --target transcribe -j 12
    if ($LASTEXITCODE -ne 0) { throw 'Transcribe C++ build failed' }
    if (-not (Same-File $binary $pin.localBuild)) { throw 'Rebuilt transcribe DLL differs; verify and record the new build before packaging' }
}
foreach ($lane in @('cpu-vulkan','cuda')) {
    $destination = Join-Path $root "build/output/transcribe/$lane/transcribe.dll"
    if (-not (Test-Path -LiteralPath (Split-Path $destination -Parent))) { continue }
    if (-not (Same-File $destination $pin.localBuild)) { Copy-Item -LiteralPath $binary -Destination $destination -Force }
}
Write-Output 'Verified transcribe.cpp v0.6.0 with CJK timestamp patch'
