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

package calnextest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Handler serves the responses by path, other paths are not found
func Handler(responses map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, ok := responses[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintln(w, resp)
	}
}

// Device starts a TLS fake serving the responses for the test and returns its host
func Device(t testing.TB, responses map[string]string) string {
	t.Helper()

	ts := httptest.NewTLSServer(Handler(responses))
	t.Cleanup(ts.Close)
	return ts.Listener.Addr().String()
}
