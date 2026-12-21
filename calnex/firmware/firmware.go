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

package firmware

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	calnexAPI "github.com/facebook/time/calnex/api"
	version "github.com/hashicorp/go-version"
	log "github.com/sirupsen/logrus"
)

// ErrRecoveryMode is returned when device is in recovery mode
var ErrRecoveryMode = errors.New("device is in recovery mode")

// channel 1 states while a module downloads, installs and restarts firmware, Progress -1 in most of them.
// Not WaitForTimeOfDay or WaitingForLinkUp: a measurement stop or a link wait shows them too.
var upgradeStates = []calnexAPI.State{
	calnexAPI.StateWaitForManagedModules,
	calnexAPI.StatePowerReset,
	calnexAPI.StateDetectingModule,
	calnexAPI.StateInitiatingDownload,
	calnexAPI.StateDownloadingNewVersion,
	calnexAPI.StateInstallingNewVersion,
	calnexAPI.StateCheckingUpdateVersion,
	calnexAPI.StateSetInitialBaudRate,
	calnexAPI.StateWaitingForDependencies,
	calnexAPI.StateApplyLicences,
	calnexAPI.StateRequestSettings,
	calnexAPI.StateApplyingSettings,
	calnexAPI.StateFetchingSettings,
}

// FW is an interface of the Firmware Version
type FW interface {
	// Version returns latest fw version available
	Version() *version.Version
	// Path returns local FW path
	Path() (string, error)
}

// CalnexUpgraderInterface represents an upgradeable firmware
type CalnexUpgraderInterface interface {
	Firmware(target string, insecureTLS bool, fw FW, apply bool, force bool) (bool, error)
	InProgress(target string, api *calnexAPI.API) (bool, error)
	ShouldUpgrade(target string, api *calnexAPI.API, fw FW, force bool) (bool, error)
}

// CalnexUpgrader represents an upgradeable firmware
type CalnexUpgrader struct{}

// ShouldUpgrade checks if Calnex firmware needs an upgrade
func (up CalnexUpgrader) ShouldUpgrade(target string, api *calnexAPI.API, fw FW, force bool) (bool, error) {
	cv, err := api.FetchVersion()
	if err != nil {
		return false, err
	}
	//remove major version 2.17.0 -> 17.0 as this is hadware revision related
	_, minor, found := strings.Cut(cv.Firmware, ".")
	if !found {
		return false, fmt.Errorf("%s: firmware version %q has no hardware revision prefix", target, cv.Firmware)
	}
	calnexVersion, err := version.NewVersion(strings.ToLower(minor))
	if err != nil {
		return false, err
	}

	if calnexVersion.LessThan(fw.Version()) || force {
		log.Debugf("%s: is running %s, latest is %s. Needs an update", target, calnexVersion, fw.Version())
		return true, nil
	}

	log.Debugf("%s: no firmware update is required", target)
	return false, nil
}

// InProgress checks if Calnex firmware upgrade is in progress
func (up CalnexUpgrader) InProgress(target string, api *calnexAPI.API) (bool, error) {
	// Checking maybe upgrade is in progress
	instrumentStatus, statusErr := api.FetchInstrumentStatus()
	if statusErr != nil {
		return false, statusErr
	}
	return inProgress(target, instrumentStatus)
}

// inProgress is InProgress on an instrument status already read
func inProgress(target string, instrumentStatus *calnexAPI.InstrumentStatus) (bool, error) {
	if instrumentStatus.IsRecoveryMode {
		log.Infof("%s: is in recovery mode", target)
		return false, ErrRecoveryMode
	}
	if instrumentStatus.Channels[calnexAPI.ChannelONE].Progress != -1 {
		log.Infof("%s: update %d%% complete", target, instrumentStatus.Channels[calnexAPI.ChannelONE].Progress)
		return true, nil
	}

	return false, nil
}

// upgrading reports whether channel 1 is in a state of the firmware upgrade
func upgrading(target string, instrumentStatus *calnexAPI.InstrumentStatus) bool {
	channel := instrumentStatus.Channels[calnexAPI.ChannelONE]
	if !slices.Contains(upgradeStates, channel.State) {
		return false
	}
	// a missing or null Progress decodes as 0
	if channel.Progress > 0 {
		log.Infof("%s: update in progress: %s %d%%", target, channel.State, channel.Progress)
	} else {
		log.Infof("%s: update in progress: %s", target, channel.State)
	}
	return true
}

// Firmware checks target Calnex firmware version and upgrades if apply is specified.
// It returns true only if it started an upgrade: false for a device that needs none, a dry run or an error.
func (up CalnexUpgrader) Firmware(target string, insecureTLS bool, fw FW, apply bool, force bool) (bool, error) {
	api, err := calnexAPI.NewAPI(target, insecureTLS, 4*time.Minute)
	if err != nil {
		return false, err
	}

	instrumentStatus, err := api.FetchInstrumentStatus()
	if err != nil {
		return false, err
	}
	// the device reports the uploaded version before its modules finish installing it
	if upgrading(target, instrumentStatus) {
		return false, nil
	}

	shouldUpgrade, err := up.ShouldUpgrade(target, api, fw, force)
	if err != nil {
		return false, err
	}

	if !shouldUpgrade {
		_, err := inProgress(target, instrumentStatus)
		return false, err
	}

	if !apply {
		log.Infof("%s: dry run. Not upgrading firmware", target)
		return false, nil
	}

	status, err := api.FetchStatus()
	if err != nil {
		return false, err
	}
	if status.MeasurementActive {
		log.Debugf("%s: stopping measurement", target)
		// stop measurement
		if err = api.StopMeasure(); err != nil {
			return false, err
		}
	}
	log.Infof("%s: updating firmware", target)
	p, err := fw.Path()
	if err != nil {
		return false, err
	}
	if _, err = api.PushVersion(p); err != nil {
		return false, err
	}
	return true, nil
}

// ParallelFirmwareUpgrade upgrades the provided list of devices in parallel.
// It returns the devices it started an upgrade on, sorted, and an error for each device that failed to upgrade.
func ParallelFirmwareUpgrade(devices []string, insecureTLS bool, fw FW, ufw CalnexUpgraderInterface, apply bool, force bool) ([]string, map[string]error) {
	var wg = sync.WaitGroup{}
	started := []string{}
	errors := make(map[string]error, len(devices))
	mu := sync.Mutex{}
	for _, device := range devices {
		wg.Go(func() {
			ok, err := ufw.Firmware(device, insecureTLS, fw, apply, force)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errors[device] = err
			}
			if ok {
				started = append(started, device)
			}
		})
	}
	wg.Wait()
	slices.Sort(started)
	return started, errors
}
