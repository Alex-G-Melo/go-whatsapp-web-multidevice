package whatsapp

import (
	"slices"
	"testing"

	domainChatStorage "github.com/aldinokemal/go-whatsapp-web-multidevice/domains/chatstorage"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

// Production 3-10 Dec 2026: after a GOWA restart the store's device was served by InitWaCLI's client. WhatsApp logged
// it out; the cleanup removed InitWaCLI's instance (ID = the store JID) but not the device the API created (a UUID),
// which kept the dead client, so every QR request failed with "invalid use of deleted device".

const registryDeviceID = "63d7b39d-f5f3-4495-b935-8d1a0ddfe729"

func startupClient(user string) (*whatsmeow.Client, *DeviceInstance) {
	jid := types.NewADJID(user, 0, 12)
	client := &whatsmeow.Client{Store: &store.Device{ID: &jid}}
	return client, NewDeviceInstance(jid.String(), client, nil) // as InitWaCLI makes it
}

func otherDevice(user string) *DeviceInstance {
	jid := types.NewADJID(user, 0, 3)
	return NewDeviceInstance("other-store-device", &whatsmeow.Client{Store: &store.Device{ID: &jid}}, nil)
}

func TestRemoteLogoutRemovesTheAPIDeviceSharingTheStartupClient(t *testing.T) {
	cases := map[string]func(m *DeviceManager, initInstance *DeviceInstance){
		// The registry is loaded first, then InitWaCLI's instance hands its client over (EnsureDefault).
		"registry first": func(m *DeviceManager, initInstance *DeviceInstance) {
			m.loadFromRegistry([]*domainChatStorage.DeviceRecord{{DeviceID: registryDeviceID, JID: initInstance.JID()}})
			m.EnsureDefault(initInstance)
		},
		// InitWaCLI registers first; the registry record then replaces it and takes over its client.
		"startup client first": func(m *DeviceManager, initInstance *DeviceInstance) {
			m.EnsureDefault(initInstance)
			m.loadFromRegistry([]*domainChatStorage.DeviceRecord{{DeviceID: registryDeviceID, JID: initInstance.JID()}})
		},
	}
	for name, register := range cases {
		t.Run(name, func(t *testing.T) {
			manager := &DeviceManager{devices: make(map[string]*DeviceInstance)}
			client, initInstance := startupClient("5541900000001")
			register(manager, initInstance)
			other := otherDevice("5541900000002")
			manager.devices[other.ID()] = other

			registered, ok := manager.GetDevice(registryDeviceID)
			if !ok || registered.GetClient() != client {
				t.Fatalf("setup: the API device must hold the startup client, got %v %v", ok, registered)
			}
			if initInstance.ID() == registryDeviceID {
				t.Fatal("setup: the logout event's instance must carry the store JID, not the API device ID")
			}

			initInstance.SetOnLoggedOut(loggedOutCleanup(manager, client))
			initInstance.TriggerLoggedOut() // what handleLoggedOut does after disconnecting

			if _, ok := manager.GetDevice(registryDeviceID); ok {
				t.Fatal("the API device kept the logged-out client; its QR would fail with 'invalid use of deleted device'")
			}
			if _, ok := manager.GetDevice(initInstance.ID()); ok {
				t.Fatal("the startup instance must be removed too")
			}
			if kept, ok := manager.GetDevice(other.ID()); !ok || kept != other {
				t.Fatal("a device with another client must stay")
			}
		})
	}
}

func TestRemoveDevicesUsingClientMatchesTheClientNotTheNumber(t *testing.T) {
	manager := &DeviceManager{devices: make(map[string]*DeviceInstance)}
	client, holder := startupClient("5541900000001")
	manager.devices[registryDeviceID] = NewDeviceInstance(registryDeviceID, client, nil)
	manager.devices[holder.ID()] = holder
	// Same number, re-paired: another client, so it is not touched.
	_, repaired := startupClient("5541900000001")
	manager.devices["repaired"] = repaired

	removed := manager.RemoveDevicesUsingClient(client)
	slices.Sort(removed)
	want := []string{holder.ID(), registryDeviceID}
	slices.Sort(want)
	if !slices.Equal(removed, want) {
		t.Fatalf("removed %v, want %v", removed, want)
	}
	if _, ok := manager.GetDevice("repaired"); !ok {
		t.Fatal("a re-paired device with the same number but another client must stay")
	}
	if got := manager.RemoveDevicesUsingClient(nil); got != nil {
		t.Fatalf("a nil client removes nothing, got %v", got)
	}
}
