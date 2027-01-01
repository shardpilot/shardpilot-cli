# Installs shardpilot for you alone, without administrator rights. In PowerShell:
#
#   irm https://github.com/shardpilot/shardpilot-cli/raw/main/install.ps1 | iex
#
# It takes the archive of this computer from the latest release, compares it with SHA256SUMS of that release, and puts the program into
# %LOCALAPPDATA%\Programs\shardpilot. It changes nothing else: no PATH, no registry.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # the progress bar of PowerShell 5 makes a download many times slower
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $from = if ($env:SHARDPILOT_DOWNLOAD_URL) { $env:SHARDPILOT_DOWNLOAD_URL } else { 'https://github.com/shardpilot/shardpilot-cli/releases/latest/download' }
    $arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $file = if ($arch -eq 'ARM64') { 'shardpilot_windows_arm64.zip' } else { 'shardpilot_windows_amd64.zip' }
    $bin = Join-Path $env:LOCALAPPDATA 'Programs\shardpilot'
    $program = Join-Path $bin 'shardpilot.exe'
    $tmp = Join-Path $bin ('new-' + [guid]::NewGuid())
    New-Item -ItemType Directory -Force $tmp | Out-Null
    try {
        if (Test-Path $program -PathType Container) { throw "$program is a folder" }
        foreach ($one in $file, 'SHA256SUMS') { Invoke-WebRequest -UseBasicParsing "$from/$one" -OutFile (Join-Path $tmp $one) }
        $wanted = Get-Content (Join-Path $tmp 'SHA256SUMS') | ForEach-Object { $sum, $name = $_ -split '\s+\*?', 2; if ($name -eq $file) { $sum } }
        # Get-FileHash and Expand-Archive are missing in a PowerShell 5 that was started from PowerShell 7; these classes are always there.
        $stream = [IO.File]::OpenRead((Join-Path $tmp $file))
        try { $got = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($stream)) -replace '-' }
        finally { $stream.Dispose() }
        if (-not $wanted -or $wanted -ne $got) { throw "$file is not the file of the release. Try again in a minute" }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory((Join-Path $tmp $file), (Join-Path $tmp 'out'))
        $version = & (Join-Path $tmp 'out\shardpilot.exe') version
        if ($LASTEXITCODE) { throw 'the program does not run on this computer' }
        # Windows keeps a running program in its place, but lets it be renamed.
        Get-ChildItem $bin -File -Filter 'shardpilot.old-*.exe' | Remove-Item -Force -ErrorAction SilentlyContinue
        $old = Join-Path $bin ('shardpilot.old-' + [guid]::NewGuid() + '.exe')
        if (Test-Path $program) { Move-Item $program $old }
        try { Move-Item (Join-Path $tmp 'out\shardpilot.exe') $program }
        catch {
            if (Test-Path $old) { Move-Item $old $program }
            throw
        }
    }
    catch { throw "shardpilot was not installed: $($_.Exception.Message)" }
    finally { Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue }
    # The name of the person can hold letters that a PowerShell 5 garbles on the way to an AI. The variable holds none.
    "Installed: $version, in %LOCALAPPDATA%\Programs\shardpilot\shardpilot.exe"
    'To work with colleagues, sign in next: & "$env:LOCALAPPDATA\Programs\shardpilot\shardpilot.exe" work connect'
    'In Git Bash that is: "$LOCALAPPDATA/Programs/shardpilot/shardpilot.exe" work connect'
    'That opens a page in the browser and waits up to ten minutes for the yes of the person.'
}
