#requires -Version 7.0
param(
    [ValidateRange(1, 5)][int]$Samples = 3,
    [Parameter(Mandatory)][string]$OutputPath,
    [switch]$CollectResources,
    [switch]$CompareParallel
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
$outputFile = [IO.Path]::GetFullPath($OutputPath)
if (Test-Path -LiteralPath $outputFile) { throw "Output already exists: $outputFile" }
if ($CollectResources) {
    if (-not $IsWindows) { throw 'Resource collection currently requires Windows' }
    if ($null -eq ('Pinica.ClientTimingResources' -as [type])) {
        # Retained process handles expose lifetime peaks even after a short child exits.
        Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using Microsoft.Win32.SafeHandles;

namespace Pinica {
    public static class ClientTimingResources {
        [StructLayout(LayoutKind.Sequential)]
        private struct MemoryCounters {
            public uint Size, PageFaultCount;
            public UIntPtr PeakWorkingSetSize, WorkingSetSize;
            public UIntPtr QuotaPeakPagedPoolUsage, QuotaPagedPoolUsage;
            public UIntPtr QuotaPeakNonPagedPoolUsage, QuotaNonPagedPoolUsage;
            public UIntPtr PagefileUsage, PeakPagefileUsage;
        }

        [DllImport("psapi.dll", SetLastError = true)]
        private static extern bool GetProcessMemoryInfo(
            SafeProcessHandle process, out MemoryCounters counters, uint size);

        public static ulong PeakWorkingSetBytes(SafeProcessHandle process) {
            MemoryCounters counters;
            if (!GetProcessMemoryInfo(process, out counters,
                (uint)Marshal.SizeOf<MemoryCounters>()))
                throw new Win32Exception(Marshal.GetLastWin32Error());
            return counters.PeakWorkingSetSize.ToUInt64();
        }
    }
}
'@
    }
}
$go = (Get-Command go -CommandType Application).Source
$names = @(
    'TestRemoteReadRetrySharesDeadline',
    'TestRemoteWriteUploadCancellationDoesNotReplay',
    'TestRemoteWriteSubmissionStagesDoNotReplay',
    'TestRemoteReadPipeResponseMustFinish',
    'TestRemoteReadPipeResponseRetryIsBounded',
    'TestRemoteWriteRetrySharesDeadline',
    'TestRemoteWriteRetryRequiresDialFailure',
    'TestRemoteWriteRetryStopsOnCancellation',
    'TestRemoteReadTracePreservesTransport'
)
$pattern = '^(' + ($names -join '|') + ')$'

function Invoke-TimedProcess([string]$File, [string[]]$Arguments, [int]$TimeoutMs) {
    $info = [Diagnostics.ProcessStartInfo]::new()
    $info.FileName = $File
    $info.WorkingDirectory = $repo
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    foreach ($argument in $Arguments) { $info.ArgumentList.Add($argument) }
    $process = [Diagnostics.Process]::new()
    $process.StartInfo = $info
    $watch = [Diagnostics.Stopwatch]::StartNew()
    try {
        [void]$process.Start()
        if ($CollectResources) { $ownedHandle = $process.SafeHandle }
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        $timedOut = -not $process.WaitForExit($TimeoutMs)
        if ($timedOut) {
            # Only this invocation's child and descendants are owned by the probe.
            $process.Kill($true)
            $process.WaitForExit()
        }
        $outText = $stdout.GetAwaiter().GetResult()
        $errText = $stderr.GetAwaiter().GetResult()
        $watch.Stop()
        $resources = $null
        if ($CollectResources) {
            # Query only the process we started; these counters exclude descendants.
            $resources = [ordered]@{
                scope = 'Started process only; descendants excluded'
                cpuMs = $process.TotalProcessorTime.TotalMilliseconds
                userCpuMs = $process.UserProcessorTime.TotalMilliseconds
                kernelCpuMs = $process.PrivilegedProcessorTime.TotalMilliseconds
                peakWorkingSetBytes = [Pinica.ClientTimingResources]::PeakWorkingSetBytes($ownedHandle)
            }
        }
        return [pscustomobject]@{
            arguments = $Arguments
            elapsedMs = $watch.Elapsed.TotalMilliseconds
            exitCode = $process.ExitCode
            timedOut = $timedOut
            resources = $resources
            stdout = $outText
            stderr = $errText
        }
    } finally {
        $process.Dispose()
    }
}

$head = Invoke-TimedProcess 'git' @('rev-parse', 'HEAD') 10000
$environment = Invoke-TimedProcess $go @('env', '-json', 'GOVERSION', 'GOOS', 'GOARCH', 'GOFLAGS', 'CGO_ENABLED') 10000
if ($head.exitCode -ne 0 -or $environment.exitCode -ne 0) { throw 'Cannot record source or toolchain metadata' }
$result = [ordered]@{
    sourceHead = $head.stdout.Trim()
    startedUtc = [DateTime]::UtcNow.ToString('o')
    powershell = $PSVersionTable.PSVersion.ToString()
    toolchain = ($environment.stdout | ConvertFrom-Json)
    gomaxprocs = $env:GOMAXPROCS
    gogc = $env:GOGC
    cachePolicy = 'Existing Go build cache retained; direct test binary with -test.count=1; no result cache'
    resourcePolicy = $(if ($CollectResources) { 'Windows lifetime CPU and peak working set for each started process; descendants and companion software excluded; collection outside wall-time phases except handle retention' } else { 'Disabled' })
    testNames = $names
    testPattern = $pattern
    samples = @()
    success = $false
    error = $null
}
try {
    foreach ($index in 1..$Samples) {
        $row = [ordered]@{ sample = $index }
        $result.samples += $row
        $directory = Join-Path ([IO.Path]::GetTempPath()) ('pinica-client-timing-' + [guid]::NewGuid().ToString('N'))
        try {
            $watch = [Diagnostics.Stopwatch]::StartNew()
            [void][IO.Directory]::CreateDirectory($directory)
            $binary = Join-Path $directory $(if ($IsWindows) { 'client.test.exe' } else { 'client.test' })
            $watch.Stop()
            $row.prepareMs = $watch.Elapsed.TotalMilliseconds
            $row.build = Invoke-TimedProcess $go @('test', './internal/client', '-p=1', '-c', '-o', $binary) 60000
            if ($row.build.timedOut -or $row.build.exitCode -ne 0) { throw "Sample $index build failed" }
            # Hashing and parsing are evidence collection outside the four measured phases.
            $row.binarySHA256 = (Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash.ToLowerInvariant()
            $executionOrder = @('default')
            if ($CompareParallel) {
                # Alternate which mode runs first on the same binary.
                $executionOrder = if ($index % 2 -eq 1) { 'default', 'serial' } else { 'serial', 'default' }
                $row.executionOrder = $executionOrder
            }
            foreach ($mode in $executionOrder) {
                $testArguments = @(('-test.run=' + $pattern), '-test.count=1', '-test.v', '-test.timeout=30s')
                if ($mode -eq 'serial') {
                    $testArguments += '-test.parallel=1'
                    $runKey = 'serialRun'
                    $testsKey = 'serialTopTests'
                } else {
                    $runKey = 'run'
                    $testsKey = 'topTests'
                }
                $run = Invoke-TimedProcess $binary $testArguments 40000
                $row[$runKey] = $run
                $topTests = @([regex]::Matches($run.stdout, '(?m)^--- PASS: (Test\S+) \(([0-9.]+)s\)\r?$') | ForEach-Object {
                    [pscustomobject]@{ name = $_.Groups[1].Value; seconds = [double]::Parse($_.Groups[2].Value, [Globalization.CultureInfo]::InvariantCulture) }
                })
                $row[$testsKey] = $topTests
                if ($run.timedOut -or $run.exitCode -ne 0 -or
                    $topTests.Count -ne $names.Count -or
                    @($names | Where-Object { $_ -notin $topTests.name }).Count -ne 0) {
                    throw "Sample $index ($mode) did not pass the exact nine-test selection"
                }
            }
        } finally {
            $watch = [Diagnostics.Stopwatch]::StartNew()
            if (Test-Path -LiteralPath $directory) { Remove-Item -LiteralPath $directory -Recurse -Force }
            $watch.Stop()
            $row.cleanupMs = $watch.Elapsed.TotalMilliseconds
            $row.cleaned = -not (Test-Path -LiteralPath $directory)
        }
    }
    $result.success = $true
} catch {
    $result.error = $_.Exception.Message
} finally {
    $result.finishedUtc = [DateTime]::UtcNow.ToString('o')
    $json = $result | ConvertTo-Json -Depth 12
    # CreateNew prevents overwriting prior evidence, including a concurrent writer's file.
    $stream = [IO.File]::Open($outputFile, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write)
    try {
        $writer = [IO.StreamWriter]::new($stream, [Text.UTF8Encoding]::new($false))
        try { $writer.WriteLine($json) } finally { $writer.Dispose() }
    } finally { $stream.Dispose() }
}
if (-not $result.success) { throw $result.error }
$result.samples | ForEach-Object {
    [pscustomobject]@{ sample = $_.sample; prepareMs = $_.prepareMs; buildMs = $_.build.elapsedMs; runMs = $_.run.elapsedMs; cleanupMs = $_.cleanupMs; tests = $_.topTests.Count; cleaned = $_.cleaned }
} | Format-Table -AutoSize
