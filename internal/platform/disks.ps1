# The parent decodes stdout as UTF-8 even on a non-English Windows installation.
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$rows = @()
$issues = @()
$system = $false
$systemVolumes = @()
$disks = @()
try {
    $disks = @(Get-Disk)
} catch {
    $issues += @{message=$_.Exception.Message}
}
foreach ($k in $disks) {
    $n = $null
    try {
        if ($null -eq $k.Number) { throw 'Missing disk number' }
        $n = [int]$k.Number
        $row = @{number=$n; blocked=$true}
        $rows += $row
        if ($null -eq $k.IsBoot -or $null -eq $k.IsSystem) { throw 'Unknown boot or system status' }
        $row.boot = [bool]$k.IsBoot
        $row.system = [bool]$k.IsSystem
        if ($row.system) { $system = $true }
        if ($row.boot -or $row.system) { continue }
        if ($null -eq $k.Size -or $null -eq $k.IsReadOnly) { throw 'Unknown size or write protection' }
        $row.size = [long]$k.Size
        # Get-Disk can expose the formatted enum. Use the underlying CIM
        # value when present, never the translated display name.
        $bus = $k.BusType
        if ($k.CimInstanceProperties) { $bus = $k.CimInstanceProperties['BusType'].Value }
        $row.bus = [int]$bus
        $row.read_only = [bool]$k.IsReadOnly
        if ($row.size -lt 1GB) { continue }
        # A failed detail query can be recovered independently. Keep the
        # original bus, size and protection flags for the second check.
        $row.blocked = $false
        # A blank card or a partition without a Windows filesystem can
        # have no volume. Keep its known identity, report provider errors
        # and require a successful whole-disk dismount on write.
        $details = @()
        $paths = @(Get-Partition -DiskNumber $n -ErrorAction SilentlyContinue -ErrorVariable +details | ForEach-Object {
            $p = $_
            $g = $p | Get-Volume -ErrorAction SilentlyContinue -ErrorVariable +details
            if ($g -and $g.Path) { $g.Path }
            $p.AccessPaths | Where-Object { $_ -and $_.StartsWith('\\?\Volume{') }
        } | ForEach-Object { $_.TrimEnd('\') } | Where-Object { $_ } | Select-Object -Unique)
        if ($details.Count) {
            $row.incomplete = $true
            $issues += @{number=$n; message=$details[0].Exception.Message}
        }
        $row.drive = @{name=[string]$k.FriendlyName; serial=[string]$k.SerialNumber;
            sector_size=[long]$k.LogicalSectorSize; volumes=$paths}
    } catch {
        if ($null -eq $n) { throw }
        $issues += @{number=$n; message=$_.Exception.Message}
    }
}
# Windows and its startup files may be on different physical disks.
if (-not $system) {
    try {
        $systemVolumes = @(Get-CimInstance Win32_Volume -Filter 'SystemVolume = TRUE' |
            ForEach-Object { $_.DeviceID })
    } catch {
        $issues += @{message=$_.Exception.Message}
    }
}
ConvertTo-Json -InputObject @{disks=$rows; errors=$issues; system_volumes=$systemVolumes} -Depth 6 -Compress
