package profile

import (
	"math"
	"net/http"
	"testing"
)

func TestParseSubscriptionQuota(t *testing.T) {
	for _, tt := range []struct {
		name   string
		values []string
		want   Quota
	}{
		{"case and spacing", []string{" EXPIRE = 2000000000; ToTaL=100;download=3 ; unused=yes; UpLoad=5"}, Quota{8, 100, 2000000000}},
		{"zero usage", []string{"upload=0;download=0;total=100;expire=0"}, Quota{0, 100, 0}},
		{"expiry only", []string{"expire=2000000000"}, Quota{ExpiresAt: 2000000000}},
		{"missing usage", []string{"download=1;total=100;expire=2000000000"}, Quota{ExpiresAt: 2000000000}},
		{"zero total", []string{"upload=1;download=2;total=0;expire=2000000000"}, Quota{ExpiresAt: 2000000000}},
		{"no total", []string{"download=50;upload=10"}, Quota{}},
		{"negative", []string{"download=-5;upload=0;total=60;expire=-1"}, Quota{}},
		{"malformed", []string{"garbage;upload=1KB;download=1;total=4"}, Quota{}},
		{"overflow", []string{"upload=18446744073709551616;download=0;total=5"}, Quota{}},
		{"sum overflow", []string{"upload=18446744073709551615;download=1;total=18446744073709551615;expire=123"}, Quota{ExpiresAt: 123}},
		{"uint64 bound", []string{"upload=0;download=18446744073709551615;total=18446744073709551615"}, Quota{math.MaxUint64, math.MaxUint64, 0}},
		{"over allowance", []string{"upload=0;download=101;total=100"}, Quota{101, 100, 0}},
		{"invalid timestamp", []string{"expire=2000000000000;total=5;download=1;upload=2"}, Quota{3, 5, 0}},
		{"split header", []string{"upload=2;download=3", "total=100"}, Quota{5, 100, 0}},
		{"conflicting counter", []string{"upload=1;upload=2;download=1;total=10;expire=123"}, Quota{ExpiresAt: 123}},
		{"absent", nil, Quota{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseQuota(http.Header{"sUbScRiPtIoN-uSeRiNfO": tt.values})
			if got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
