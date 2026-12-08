param(
    [ValidateRange(1, 64)][int]$SamplesPerFamily = 32,
    [ValidateRange(100, 2000)][int]$TimeoutMilliseconds = 700
)

# Own loopback sockets only; no proxy, HTTP, Go runtime or application code.
# A timeout is evidence, not a reason to change system settings or retry until pass.
$probeResults = @()
foreach ($probeIndex in 1..$SamplesPerFamily) {
    foreach ($probeFamily in @('IPv4', 'IPv6')) {
        $probeIP = if ($probeFamily -eq 'IPv4') { [Net.IPAddress]::Loopback } else { [Net.IPAddress]::IPv6Loopback }
        $probeListener = [Net.Sockets.TcpListener]::new($probeIP, 0)
        $probeClient = [Net.Sockets.TcpClient]::new($probeIP.AddressFamily)
        $probeWatch = [Diagnostics.Stopwatch]::StartNew()
        try {
            $probeListener.Start()
            $probePort = $probeListener.LocalEndpoint.Port
            $probeConnect = $probeClient.ConnectAsync($probeIP, $probePort)
            $probeFinished = $probeConnect.Wait($TimeoutMilliseconds)
            $probeRow = [ordered]@{
                sample = $probeIndex
                family = $probeFamily
                port = $probePort
                connected = $probeFinished -and $probeClient.Connected
                elapsedMs = $probeWatch.ElapsedMilliseconds
                listenerPending = $probeListener.Pending()
                localEndpoint = [string]$probeClient.Client.LocalEndPoint
            }
            if (-not $probeRow.connected) {
                $probeRow['tcpState'] = @(Get-NetTCPConnection -ErrorAction SilentlyContinue |
                    Where-Object { $_.LocalPort -eq $probePort -or ($_.RemotePort -eq $probePort -and ($_.RemoteAddress -eq '127.0.0.1' -or $_.RemoteAddress -eq '::1')) } |
                    Select-Object LocalAddress, LocalPort, RemoteAddress, RemotePort, State)
                # One controlled retry against the SAME live listener distinguishes
                # a persistent port exclusion from an intermittent connect failure.
                $probeRetry = [Net.Sockets.TcpClient]::new($probeIP.AddressFamily)
                try {
                    $probeRetryTask = $probeRetry.ConnectAsync($probeIP, $probePort)
                    $probeRow['sameListenerRetryConnected'] = $probeRetryTask.Wait($TimeoutMilliseconds) -and $probeRetry.Connected
                } finally {
                    $probeRetry.Dispose()
                }
            }
            $probeResults += [pscustomobject]$probeRow
        } catch {
            $probeResults += [pscustomobject]@{
                sample = $probeIndex
                family = $probeFamily
                connected = $false
                elapsedMs = $probeWatch.ElapsedMilliseconds
                error = $_.Exception.GetBaseException().Message
            }
        } finally {
            $probeClient.Dispose()
            $probeListener.Stop()
        }
    }
}
[pscustomobject]@{
    runtime = [System.Runtime.InteropServices.RuntimeInformation]::FrameworkDescription
    timeoutMs = $TimeoutMilliseconds
    samplesPerFamily = $SamplesPerFamily
    summary = @($probeResults | Group-Object family | ForEach-Object {
        [pscustomobject]@{
            family = $_.Name
            samples = $_.Count
            failures = @($_.Group | Where-Object { -not $_.connected }).Count
        }
    })
    results = $probeResults
} | ConvertTo-Json -Depth 6
