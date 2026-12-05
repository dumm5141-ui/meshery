// Copyright Meshery Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package system

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apiCorev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func TestIsPodRequired(t *testing.T) {
	type args struct {
		requiredPods []string
		pod          string
	}
	tests := []struct {
		name string
		args args
		want bool
	}{
		{
			name: "Pod '" + "test'" + " is required",
			args: args{
				requiredPods: []string{"test", "test1", "test2"},
				pod:          "test",
			},
			want: true,
		},
		{
			name: "Pod '" + "test'" + " is not required",
			args: args{
				requiredPods: []string{"test1", "test2"},
				pod:          "test",
			},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsPodRequired(tt.args.requiredPods, tt.args.pod); got != tt.want {
				t.Fatalf("IsPodRequired() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFormatLogSource(t *testing.T) {
	got := formatLogSource("meshery-server-abc", "meshery")
	want := "meshery-server-abc/meshery"
	if got != want {
		t.Fatalf("formatLogSource() = %q, want %q", got, want)
	}
}

func TestStreamKubernetesLogsCancellation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		follow bool
	}{
		{name: "snapshot"},
		{name: "follow", follow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			stopped := make(chan struct{})
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(stopped)
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				close(started)
				select {
				case <-r.Context().Done():
				case <-release:
				}
			}))
			defer server.Close()
			defer close(release)

			client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			pods := []apiCorev1.Pod{{
				ObjectMeta: metav1.ObjectMeta{Name: "meshery"},
				Spec: apiCorev1.PodSpec{Containers: []apiCorev1.Container{
					{Name: "meshery"},
				}},
			}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				result <- streamKubernetesLogs(ctx, client.CoreV1().Pods("meshery"), pods, nil, tc.follow)
			}()

			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("log request did not start")
			}
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("expected context cancellation, got %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("log command did not stop after cancellation")
			}
			select {
			case <-stopped:
			case <-time.After(10 * time.Second):
				t.Fatal("server did not observe stream cancellation")
			}
		})
	}
}

func TestStreamKubernetesLogsOpenFailure(t *testing.T) {
	firstStopped := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("container") {
		case "first":
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				close(firstStopped)
			case <-release:
			}
		case "second":
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.Error(w, "unexpected container", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	defer close(release)

	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	pods := []apiCorev1.Pod{{
		ObjectMeta: metav1.ObjectMeta{Name: "meshery"},
		Spec: apiCorev1.PodSpec{Containers: []apiCorev1.Container{
			{Name: "first"},
			{Name: "second"},
		}},
	}}
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		result <- streamKubernetesLogs(ctx, client.CoreV1().Pods("meshery"), pods, nil, true)
	}()

	select {
	case err := <-result:
		if !apierrors.IsForbidden(err) {
			t.Fatalf("expected forbidden response from second container, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("log command did not return after second stream failed")
	}
	if ctx.Err() != nil {
		t.Fatalf("unexpected parent context cancellation: %v", ctx.Err())
	}
	select {
	case <-firstStopped:
	case <-time.After(10 * time.Second):
		t.Fatal("first stream remained open after second stream failed")
	}
}
