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
	"fmt"
	"strconv"
	"strings"

	"github.com/facebook/time/calnex/api"
)

// Entry is an entire line
type Entry struct {
	Float  *FloatData  `json:"double"`
	Int    *IntData    `json:"int"`
	Normal *NormalData `json:"normal"`
}

// FloatData data with floats
type FloatData struct {
	Value float64 `json:"value"`
}

// IntData data with int
type IntData struct {
	Time int `json:"time"`
}

// NormalData data with normal
type NormalData struct {
	Channel  string `json:"channel"`
	Target   string `json:"target"`
	Protocol string `json:"protocol"`
	Source   string `json:"source"`
}

// entryFromCSV generates Entry from CSV
func entryFromCSV(csvLine []string, channel, target, protocol, source string) (*Entry, error) {
	if len(csvLine) < 2 {
		return nil, fmt.Errorf("malformed measurement record: want at least 2 fields, got %d", len(csvLine))
	}

	timestamp, err := strconv.ParseInt(strings.Split(csvLine[0], ".")[0], 10, 64)
	if err != nil {
		return nil, err
	}

	value, err := strconv.ParseFloat(csvLine[1], 64)
	if err != nil {
		return nil, err
	}

	return entryFromSample(api.Sample{Timestamp: float64(timestamp), Value: value}, channel, target, protocol, source), nil
}

// entryFromSample generates Entry from a sample.
func entryFromSample(sample api.Sample, channel, target, protocol, source string) *Entry {
	return &Entry{
		Float:  &FloatData{Value: sample.Value},
		Int:    &IntData{Time: int(sample.Timestamp)},
		Normal: &NormalData{Channel: channel, Target: target, Protocol: protocol, Source: source},
	}
}
