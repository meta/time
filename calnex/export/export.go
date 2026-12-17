/*
Copyright (c) Facebook, Inc. and its affiliates.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package export

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"slices"
	"time"

	"github.com/facebook/time/calnex/api"
	"github.com/facebook/time/calnex/config"
	log "github.com/sirupsen/logrus"
)

var errNoUsedChannels = errors.New("no used channels")
var errNoTarget = errors.New("no target succeeds")

// returns true if the error is a hard failure
func isHardFailure(err error) bool {
	if opErr, ok := errors.AsType[*net.OpError](err); ok {
		if opErr.Timeout() || !opErr.Temporary() {
			return true
		}
	}
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		if urlErr.Timeout() || !urlErr.Temporary() {
			return true
		}
	}
	return false
}

// Export data from the device about specified channels to the specified output
func Export(source string, insecureTLS bool, allData bool, channels []api.Channel, l Logger) (err error) {
	var success bool
	calnexAPI, err := api.NewAPI(source, insecureTLS, 2*time.Minute)
	if err != nil {
		return err
	}

	if len(channels) == 0 {
		channels, err = calnexAPI.FetchUsedChannels()
		if err != nil {
			return errNoUsedChannels
		}
	}

	for _, channel := range channels {
		printSuccess := true

		probe, err := calnexAPI.FetchChannelProbe(channel)
		if err != nil {
			log.Warnf("%s: failed to fetch protocol from channel %s: %v", source, channel, err)
			if isHardFailure(err) {
				return err
			}
			continue
		}
		target, err := calnexAPI.FetchChannelTarget(channel, *probe)
		if err != nil {
			log.Warnf("%s: failed to fetch target from channel %s: %v", source, channel, err)
			if isHardFailure(err) {
				return err
			}
			continue
		}
		csvLines, err := calnexAPI.FetchCsv(channel, allData)
		if err != nil {
			log.Warnf("%s: failed to fetch data from channel %s: %v", source, channel, err)
			if isHardFailure(err) {
				return err
			}
			continue
		}

		for _, csvLine := range csvLines {
			entry, err := entryFromCSV(csvLine, string(channel), target, string(*probe), source)
			if err != nil {
				printSuccess = false
				log.Errorf("%s failed to generate scribe line for channel %s: %v", source, channel, err)
				break
			}

			l.PrintEntry(entry)
		}
		success = success || printSuccess
	}

	if !success {
		return errNoTarget
	}

	return nil
}

// WithConfig exports a device in a single request, with the targets from measure.
// allData needs the whole buffer and an empty measure needs the device targets, both use Export
func WithConfig(source string, insecureTLS, allData bool, measure map[api.Channel]config.MeasureConfig, l Logger) error {
	if allData || len(measure) == 0 {
		return Export(source, insecureTLS, allData, slices.Sorted(maps.Keys(measure)), l)
	}

	return exportSingleRequest(source, insecureTLS, measure, l)
}

// exportSingleRequest exports all channels from one /api/fetch/meta req
func exportSingleRequest(source string, insecureTLS bool, measure map[api.Channel]config.MeasureConfig, l Logger) error {
	calnexAPI, err := api.NewAPI(source, insecureTLS, 2*time.Minute)
	if err != nil {
		return err
	}

	measurements, err := calnexAPI.FetchMeasurements()
	if err != nil {
		return err
	}

	if len(measurements.Channels) == 0 {
		return fmt.Errorf("%s: device reports no active channels", source)
	}

	var errs []error
	reported := make(map[api.Channel]bool, len(measurements.Channels))
	for _, measured := range measurements.Channels {
		reported[measured.Channel] = true
		// Use the config target, the device reports incomplete ones
		mc := measure[measured.Channel]
		// The samples are already consumed, export them and report the stale config
		var target string
		switch {
		case mc.Target == "":
			if len(measured.Samples) > 0 {
				errs = append(errs, fmt.Errorf("%s: channel %s is not in the config, exported without a target",
					source, measured.Channel))
			}
		case mc.Probe != measured.Probe:
			if len(measured.Samples) > 0 {
				errs = append(errs, fmt.Errorf("%s: channel %s is configured for %s but measures %s, exported without a target",
					source, measured.Channel, mc.Probe, measured.Probe))
			}
		default:
			target = mc.Target
		}

		for _, sample := range measured.Samples {
			l.PrintEntry(entryFromSample(sample, string(measured.Channel), target, string(measured.Probe), source))
		}
	}

	// The per channel export warned for a configured channel it could not read
	for _, ch := range slices.Sorted(maps.Keys(measure)) {
		if !reported[ch] {
			log.Warnf("%s: channel %s is in the config but the device does not report it", source, ch)
		}
	}

	return errors.Join(errs...)
}
