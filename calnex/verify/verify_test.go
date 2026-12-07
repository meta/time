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

package verify

import (
	"context"
	"errors"
	"testing"

	"github.com/facebook/time/calnex/verify/checks"
	"github.com/stretchr/testify/require"
)

func TestVerify(t *testing.T) {
	v := &VF{Checks: []checks.Check{
		&checks.Ping{Remediation: checks.PingRemediation{}},
	}}

	ctx := context.Background()
	err := Verify(ctx, "localhost", false, v, true)
	require.NoError(t, err)

	err = Verify(ctx, "1.2.3.4", false, v, true)
	require.NoError(t, err)
}

type fakeCheck struct {
	name         string
	err          error
	remediateErr error
	ran          bool
	remediated   bool
}

func (c *fakeCheck) Name() string { return c.name }

func (c *fakeCheck) Run(string, bool) error {
	c.ran = true
	return c.err
}

func (c *fakeCheck) Remediate(context.Context) (string, error) {
	c.remediated = true
	return "", c.remediateErr
}

func TestRunChecksReportsEveryCheck(t *testing.T) {
	failure := errors.New("no lock")
	pass1 := &fakeCheck{name: "ping"}
	fail := &fakeCheck{name: "gnss", err: failure}
	pass2 := &fakeCheck{name: "psu"}
	v := &VF{Checks: []checks.Check{pass1, fail, pass2}}

	results, err := RunChecks(t.Context(), "calnex01", true, v, false)
	require.NoError(t, err)
	require.Equal(t, []CheckResult{{Name: "ping"}, {Name: "gnss", Err: failure}, {Name: "psu"}}, results)
	require.False(t, fail.remediated)
}

func TestRunChecksApplyStopsAtFirstFailure(t *testing.T) {
	failure := errors.New("no lock")
	remediationErr := errors.New("reboot failed")
	fail := &fakeCheck{name: "gnss", err: failure, remediateErr: remediationErr}
	after := &fakeCheck{name: "psu"}
	v := &VF{Checks: []checks.Check{fail, after}}

	results, err := RunChecks(t.Context(), "calnex01", true, v, true)
	require.ErrorIs(t, err, remediationErr)
	require.Equal(t, []CheckResult{{Name: "gnss", Err: failure}}, results)
	require.True(t, fail.remediated)
	require.False(t, after.ran)

	// Verify keeps returning the remediation error
	require.ErrorIs(t, Verify(t.Context(), "calnex01", true, v, true), remediationErr)
}
