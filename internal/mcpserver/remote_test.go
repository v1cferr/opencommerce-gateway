package mcpserver

import (
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// What one client asks is not remembered, or another would learn it.
func TestRemoteRemembersNoQuestion(t *testing.T) {
	if !RemoteService(&service.Service{}).Forgetful {
		t.Error("it remembers what was asked")
	}
}
