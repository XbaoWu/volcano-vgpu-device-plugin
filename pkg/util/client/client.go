/*
Copyright 2024 The HAMi Authors.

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

	"github.com/urfave/cli/v2"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"

	pluginflags "volcano.sh/k8s-device-plugin/pkg/flags"
)

var (
	kubeClient   kubernetes.Interface
	clientConfig pluginflags.KubeClientConfig
	once         sync.Once
)

// Flags returns the Kubernetes client flags. They must be parsed before GetClient is called.
func Flags() []cli.Flag {
	return clientConfig.Flags()
}

// GetClient returns the shared Kubernetes client singleton.
func GetClient() kubernetes.Interface {
	once.Do(func() {
		var err error
		kubeClient, err = NewClientWithConfig(clientConfig)
		if err != nil {
			klog.Errorf("Failed to initialize Kubernetes client: %v", err)
			panic(err)
		}
	})
	return kubeClient
}

// SetClient overrides the Kubernetes client singleton (primarily for testing).
// It must not be called concurrently with GetClient or ResetClient.
func SetClient(c kubernetes.Interface) {
	kubeClient = c
	once = sync.Once{}
	once.Do(func() {})
}

// ResetClient resets the Kubernetes client singleton (primarily for testing).
// It must not be called concurrently with GetClient or SetClient.
func ResetClient() {
	kubeClient = nil
	once = sync.Once{}
}

// NewClientWithConfig connects using explicitly provided Kubernetes client settings.
func NewClientWithConfig(clientConfig pluginflags.KubeClientConfig) (kubernetes.Interface, error) {
	qps := float32(clientConfig.KubeAPIQPS)
	if math.IsNaN(float64(qps)) || math.IsInf(float64(qps), 0) || qps <= 0 {
		klog.Warningf("Invalid Kubernetes API QPS %v; falling back to default %v", clientConfig.KubeAPIQPS, rest.DefaultQPS)
		clientConfig.KubeAPIQPS = float64(rest.DefaultQPS)
	}
	if clientConfig.KubeAPIBurst <= 0 {
		klog.Warningf("Invalid Kubernetes API burst %d; falling back to default %d", clientConfig.KubeAPIBurst, rest.DefaultBurst)
		clientConfig.KubeAPIBurst = rest.DefaultBurst
	}

	// Preserve the previous default lookup before falling back to in-cluster credentials.
	if clientConfig.KubeConfig == "" {
		clientConfig.KubeConfig = filepath.Join(os.Getenv("HOME"), ".kube", "config")
	}
	config, err := clientConfig.NewClientSetConfig()
	if err != nil && clientConfig.KubeConfig != "" {
		klog.Infof("BuildConfigFromFlags failed for file %s: %v using inClusterConfig", clientConfig.KubeConfig, err)
		clientConfig.KubeConfig = ""
		config, err = clientConfig.NewClientSetConfig()
	}
	if err != nil {
		return nil, err
	}
	klog.Infof("Kubernetes client rate limits: QPS=%v, Burst=%d", config.QPS, config.Burst)
	return kubernetes.NewForConfig(config)
}
