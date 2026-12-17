# Time

[![lint](https://github.com/facebook/time/actions/workflows/lint.yml/badge.svg)](https://github.com/facebook/time/actions/workflows/lint.yml)
[![test](https://github.com/facebook/time/actions/workflows/test.yml/badge.svg)](https://github.com/facebook/time/actions/workflows/test.yml)
[![codecov](https://codecov.io/gh/meta/time/branch/main/graph/badge.svg?token=vucpIU4aIq)](https://codecov.io/gh/meta/time)
![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/facebook/time)
[![GoDoc](https://pkg.go.dev/badge/github.com/facebook/time?status.svg)](https://pkg.go.dev/github.com/facebook/time?tab=doc)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](https://opensource.org/licenses/Apache-2.0)
[![COPR](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fcopr.fedorainfracloud.org%2Fapi_3%2Fpackage%3Fownername%3D%2540meta%26projectname%3Dtime%26packagename%3Dfacebook-time%26with_latest_build%3DTrue&query=%24.builds.latest.state&label=COPR)](https://copr.fedorainfracloud.org/coprs/g/meta/time/)

# Contents

- [Installation](#Installation)
- [Documentation](#Documentation)
- [License](#License)

## Installation

Fedora and EPEL package each tool as its own RPM, built from [facebook-time](https://src.fedoraproject.org/rpms/facebook-time): `caliper`, `calnex`, `fbclock`, `ntpcheck`, `ntpresponder`, `ntripper`, `pshark`, `ptp4u`, `ptpcheck`, `sa53`, `sptp` and `ziffy`. On RHEL and CentOS, enable EPEL first. For example:

    sudo dnf install ptp4u sptp

## Documentation

Collection of Meta's Time Libraries such as NTP and PTP

### cmd
All executables provided by this repo.

### NTP
NTP-specific libraries, including protocol implementation.

### PTP
PTP-specific libraries, including protocol implementation.

### Leaphash
Utility package for computing the hash value of the official leap-second.list document

### leapsectz
Utility package for obtaining leap second information from the system timezone database

### PHC
Library to work with PTP Hardware Clock (PHC).

### Timestamp
Library to work with NIC hardware/software timestamps.

### oscillatord
Implementation of monitoring protocol used by Orolia [oscillatord](https://github.com/Orolia2s/oscillatord).

### Calnex
Command line tool and library for a Calnex Sentinel device.

### Caliper
Command line tool for parsing Luciol OTDR trace files when measuring system/cable latencies of Huber-Suhner GNSS-over-fiber systems

### sa53
Command line tool and library for the Microchip SA53 atomic clock on Celestica time cards.

### fbclock
Client C library and Go daemon to provide TrueTime API based on PTP time.

### servo
Pi servo library

### clock
Wrapper around CLOCK_ADJTIME syscall

### NTRIP
NTRIP v1 SOURCE client library for pushing RTCM correction data to an NTRIP caster. Supports HTTP CONNECT proxy with TLS client certificate authentication.

### ntripper
Command line tool that reads RTCM3 and UBX-RXM-RAWX data from an oscillatord Unix socket and pushes RTCM corrections to an NTRIP caster, generating MSM7 messages from raw observations when available.

### RTCM
Parser and scanner for RTCM 10403.x (RTCM3) binary frames used for GNSS correction data. Includes CRC-24Q validation and stream synchronization.

# License
time is licensed under Apache 2.0 as found in the [LICENSE file](LICENSE).
