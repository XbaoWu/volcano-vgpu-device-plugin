/*
Copyright 2026 The HAMi Authors.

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

package client

import (
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes/fake"
	pluginflags "volcano.sh/k8s-device-plugin/pkg/flags"
)

func TestNewClientWithoutConfigReturnsError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	c, err := NewClientWithConfig(pluginflags.KubeClientConfig{KubeAPIQPS: 5, KubeAPIBurst: 10})
	require.Error(t, err)
	require.Nil(t, c)
}

func TestSetAndResetClient(t *testing.T) {
	ResetClient()
	t.Cleanup(ResetClient)
	fakeClient := fake.NewClientset()
	SetClient(fakeClient)
	require.Same(t, fakeClient, GetClient())
	ResetClient()
	require.Nil(t, kubeClient)
}

func TestConfiguredClientIsSharedAndReset(t *testing.T) {
	ResetClient()
	originalConfig := clientConfig
	t.Cleanup(func() {
		ResetClient()
		clientConfig = originalConfig
	})

	path := filepath.Join(t.TempDir(), "config")
	clientConfig = pluginflags.KubeClientConfig{KubeConfig: path, KubeAPIQPS: 0.001, KubeAPIBurst: 3}

	config := `apiVersion: v1
kind: Config
clusters:
- cluster:
    server: http://127.0.0.1:12345
  name: test
contexts:
- context:
    cluster: test
  name: test
current-context: test
`
	require.NoError(t, os.WriteFile(path, []byte(config), 0600))
	const callers = 20
	clients := make([]interface{}, callers)
	var wg sync.WaitGroup
	for i := range clients {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			clients[i] = GetClient()
		}(i)
	}
	wg.Wait()
	for _, client := range clients {
		require.Same(t, clients[0], client)
	}
	ResetClient()
	reinitialized := GetClient()
	require.NotSame(t, clients[0], reinitialized)
	require.Equal(t, float32(0.001), reinitialized.CoreV1().RESTClient().GetRateLimiter().QPS())
}

func TestDefaultKubeconfigLookup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	path := filepath.Join(home, ".kube", "config")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(`apiVersion: v1
kind: Config
clusters:
- cluster:
    server: http://127.0.0.1:12345
  name: test
contexts:
- context:
    cluster: test
  name: test
current-context: test
`), 0600))
	client, err := NewClientWithConfig(pluginflags.KubeClientConfig{KubeAPIQPS: 2, KubeAPIBurst: 3})
	require.NoError(t, err)
	require.Equal(t, float32(2), client.CoreV1().RESTClient().GetRateLimiter().QPS())
}

func TestNewClientWithConfigAppliesRateLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	config := `apiVersion: v1
kind: Config
clusters:
- cluster:
    server: http://127.0.0.1:12345
  name: test
contexts:
- context:
    cluster: test
  name: test
current-context: test
`
	require.NoError(t, os.WriteFile(path, []byte(config), 0600))
	tests := []struct {
		name    string
		qps     float64
		burst   int
		wantQPS float32
	}{
		{name: "configured", qps: 0.001, burst: 3, wantQPS: 0.001},
		{name: "zero", qps: 0, burst: 0, wantQPS: 5},
		{name: "negative", qps: -1, burst: -1, wantQPS: 5},
		{name: "nan", qps: math.NaN(), burst: 3, wantQPS: 5},
		{name: "overflow", qps: math.MaxFloat64, burst: 3, wantQPS: 5},
		{name: "underflow", qps: math.SmallestNonzeroFloat64, burst: 3, wantQPS: 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClientWithConfig(pluginflags.KubeClientConfig{
				KubeConfig: path, KubeAPIQPS: tt.qps, KubeAPIBurst: tt.burst,
			})
			require.NoError(t, err)
			limiter := client.CoreV1().RESTClient().GetRateLimiter()
			require.NotNil(t, limiter)
			require.Equal(t, tt.wantQPS, limiter.QPS())
		})
	}
}
