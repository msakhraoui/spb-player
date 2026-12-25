#Requires -Version 5.1
# spb installer: irm https://raw.githubusercontent.com/msakhraoui/spb-player/main/install.ps1 | iex
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    if ((Get-ExecutionPolicy) -in 'Restricted', 'AllSigned') {
      Set-ExecutionPolicy RemoteSigned -Scope CurrentUser -Force
    }
    $repo = 'msakhraoui/spb-player'
    $dir  = Join-Path $env:LOCALAPPDATA 'Programs\spb'
    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }

    # 1. Dependencies through Scoop (handles PATH itself, no admin needed).
    if (-not (Get-Command scoop -ErrorAction SilentlyContinue)) {
        $admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole('Administrators')
        $setup = Invoke-RestMethod get.scoop.sh
        if ($admin) { Invoke-Expression "& {$setup} -RunAsAdmin" }
        else { Invoke-Expression "& {$setup}" }
        $env:Path = "$HOME\scoop\shims;$env:Path"
    }
    if (-not (Get-Command git -ErrorAction SilentlyContinue)) { scoop install git }
    if (-not (scoop bucket list | Out-String).Contains('extras')) { scoop bucket add extras }
    foreach ($dep in 'mpv', 'yt-dlp', 'deno', 'ffmpeg') {
        if (-not (Get-Command $dep -ErrorAction SilentlyContinue)) { scoop install $dep }
        if (-not (Get-Command $dep -ErrorAction SilentlyContinue)) { throw "could not install $dep" }
    }

    # 2. Download and verify spb.
    $asset = "spb_windows_$arch.zip"
    $base  = "https://github.com/$repo/releases/latest/download"
    $tmp   = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Invoke-WebRequest "$base/$asset" -OutFile "$tmp\$asset" -UseBasicParsing
        Invoke-WebRequest "$base/checksums.txt" -OutFile "$tmp\checksums.txt" -UseBasicParsing
        $line = Get-Content "$tmp\checksums.txt" |
            Where-Object { $_ -match ('\s\*?' + [regex]::Escape($asset) + '$') } |
            Select-Object -First 1
        if (-not $line) { throw "no checksum for $asset" }
        if ((Get-FileHash "$tmp\$asset" -Algorithm SHA256).Hash -ne ($line -split '\s+')[0]) {
            throw "checksum mismatch for $asset"
        }
        Expand-Archive "$tmp\$asset" -DestinationPath $tmp -Force
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
        Copy-Item "$tmp\spb.exe" "$dir\spb.exe" -Force
    }
    finally {
        Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    # 3. User PATH, keeping %VARIABLES% unexpanded.
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
    $old = $key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
    $parts = @($old -split ';' | Where-Object { $_ })
    if ($parts -notcontains $dir) {
        $key.SetValue('Path', (($parts + $dir) -join ';'), 'ExpandString')
        # Setting any variable notifies Windows that the environment changed.
        [Environment]::SetEnvironmentVariable('SPB_REFRESH', '1', 'User')
        [Environment]::SetEnvironmentVariable('SPB_REFRESH', $null, 'User')
    }
    $key.Close()
    if (($env:Path -split ';') -notcontains $dir) { $env:Path = "$dir;$env:Path" }

    Write-Host "Done. Type: spb"
}
