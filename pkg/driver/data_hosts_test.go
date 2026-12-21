// Copyright 2026 Synology Inc.

package driver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SynologyOpenSource/synology-csi/pkg/dsm/webapi"
)

// dataHostService hands back one DSM, the way the driver sees it after reading
// client-info. Everything else behaves as in lookupFailingService and is not
// reached by these tests.
type dataHostService struct {
	lookupFailingService
	dsm *webapi.DSM
}

func (s *dataHostService) GetDsm(ip string) (*webapi.DSM, error) {
	if s.dsm == nil || s.dsm.Ip != ip {
		return nil, errors.New("no such DSM")
	}
	return s.dsm, nil
}

const (
	testMgmtIp        = "10.0.0.1"
	multipathdRunning = "pid 1234 running"
)

// multipathExecutor answers `multipathd show daemon`, which is how the driver
// decides whether multipath is in use.
func multipathExecutor(running bool) *recordingExecutor {
	e := &recordingExecutor{}
	if running {
		e.defaultOutput = multipathdRunning
	}
	return e
}

// allPortalsReachable keeps the tests off the network. It returns the function
// that puts the real check back.
func allPortalsReachable(except ...string) func() {
	old := portalReachable
	portalReachable = func(portal string) bool {
		for _, p := range except {
			if p == portal {
				return false
			}
		}
		return true
	}
	return func() { portalReachable = old }
}

func newDataHostNodeServer(e *recordingExecutor, dataHosts ...string) *nodeServer {
	return &nodeServer{
		dsmService: &dataHostService{dsm: &webapi.DSM{Ip: testMgmtIp, DataHosts: dataHosts}},
		tools:      NewTools(e),
	}
}

// Without dataHosts nothing changes: the data goes to the address the WebAPI is
// reached at.
func TestPortalsFallBackToTheHostWithoutDataHosts(t *testing.T) {
	ns := newDataHostNodeServer(multipathExecutor(true))

	want := []string{"10.0.0.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
	if got := ns.getNVMeTargetAddr(testMgmtIp); got != testMgmtIp {
		t.Errorf("getNVMeTargetAddr = %s, want %s", got, testMgmtIp)
	}
}

// The reported case: the WebAPI is only on the management port, and the iSCSI
// traffic ended up there too because there was no way to say otherwise.
func TestPortalsUseDataHostsInsteadOfTheHost(t *testing.T) {
	defer allPortalsReachable()()
	ns := newDataHostNodeServer(multipathExecutor(true), "10.0.1.1", "10.0.2.1")

	want := []string{"10.0.1.1:3260", "10.0.2.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
}

// Two sessions to one LUN without multipath are two unrelated disks, and
// getVolumeMountPath has no device to return for them.
func TestOnlyTheFirstDataHostIsUsedWithoutMultipath(t *testing.T) {
	ns := newDataHostNodeServer(multipathExecutor(false), "10.0.1.1", "10.0.2.1")

	want := []string{"10.0.1.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
}

func TestNVMeConnectsToTheFirstDataHost(t *testing.T) {
	ns := newDataHostNodeServer(multipathExecutor(true), "10.0.1.1", "10.0.2.1")

	if got := ns.getNVMeTargetAddr(testMgmtIp); got != "10.0.1.1" {
		t.Errorf("getNVMeTargetAddr = %s, want 10.0.1.1", got)
	}
}

// Discovery makes a record for every portal the DSM reports, so naming the
// portals to clean up always misses some. Seen on a PAS7700: six records left
// behind per volume, on every node it had been attached to.
func TestLogoutRemovesTheRecordsOfAllPortals(t *testing.T) {
	e := &recordingExecutor{sessionOutput: sessionLine(testIqn)}
	if err := newTestInitiator(e).logout(testIqn); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	del := e.find("-o delete")
	if del < 0 {
		t.Fatalf("expected the node records to be removed, ran: %v", e.ran)
	}
	if strings.Contains(e.ran[del], "--portal") {
		t.Errorf("the delete must not be limited to one portal, ran: %s", e.ran[del])
	}
}

func TestDataHostNamesAreResolved(t *testing.T) {
	ns := newDataHostNodeServer(multipathExecutor(true), "localhost")

	want := []string{"127.0.0.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
}

// 10.0.0.1 is a prefix of 10.0.0.10, and 4420 of 44200.
func TestNVMeAddressIsMatchedFieldByField(t *testing.T) {
	addr := "traddr=10.0.0.10,trsvcid=4420,src_addr=10.0.0.99"
	if !nvmeAddrMatches(addr, "10.0.0.10", 4420) {
		t.Errorf("expected %q to match 10.0.0.10:4420", addr)
	}
	if nvmeAddrMatches(addr, "10.0.0.1", 4420) {
		t.Errorf("%q must not match 10.0.0.1", addr)
	}
	if nvmeAddrMatches(addr, "10.0.0.99", 4420) {
		t.Errorf("%q must not match on its source address", addr)
	}
	if nvmeAddrMatches("traddr=10.0.0.10,trsvcid=44200", "10.0.0.10", 4420) {
		t.Errorf("port 44200 must not match 4420")
	}
}

// Several data paths are there so that one can be lost. A login that stops at
// the dead one would block every new volume instead.
func TestAnUnreachableDataHostIsLeftOut(t *testing.T) {
	defer allPortalsReachable("10.0.2.1:3260")()
	ns := newDataHostNodeServer(multipathExecutor(true), "10.0.1.1", "10.0.2.1")

	want := []string{"10.0.1.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
}

// Leaving everything out would hide the reason; the login is left to report it.
func TestPortalsAreKeptWhenNoneIsReachable(t *testing.T) {
	defer allPortalsReachable("10.0.1.1:3260", "10.0.2.1:3260")()
	ns := newDataHostNodeServer(multipathExecutor(true), "10.0.1.1", "10.0.2.1")

	want := []string{"10.0.1.1:3260", "10.0.2.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
}

// A name and the address it resolves to are one portal. Two entries for it
// would be taken for two paths and sent looking for a multipath device.
func TestDataHostsResolvingToTheSameAddressAreOnePortal(t *testing.T) {
	defer allPortalsReachable()()
	ns := newDataHostNodeServer(multipathExecutor(true), "127.0.0.1", "localhost")

	want := []string{"127.0.0.1:3260"}
	if got := ns.getPortals(testMgmtIp); !reflect.DeepEqual(got, want) {
		t.Errorf("getPortals = %v, want %v", got, want)
	}
}

// fakeSessionState writes the state file the kernel would expose for a session.
func fakeSessionState(t *testing.T, id int32, state string) {
	t.Helper()
	dir := filepath.Join(sysfsRoot, "class", "iscsi_session", fmt.Sprintf("session%d", id))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state"), []byte(state+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// iscsid keeps a session in recovery for as long as its portal stays away.
// Holding on to it would keep the volume on an address that is gone.
func TestASessionThatIsNotLoggedInDoesNotHoldTheTarget(t *testing.T) {
	old := sysfsRoot
	sysfsRoot = t.TempDir()
	defer func() { sysfsRoot = old }()

	dead := iscsiSession{Id: 7, Portal: "10.0.0.1:3260", Iqn: testIqn}
	fakeSessionState(t, dead.Id, "FAILED")

	want := []string{"10.0.1.1:3260"}
	if got := portalsForLogin(want, []iscsiSession{dead}); !reflect.DeepEqual(got, want) {
		t.Errorf("portalsForLogin = %v, want %v", got, want)
	}

	fakeSessionState(t, dead.Id, "LOGGED_IN")
	if got := portalsForLogin(want, []iscsiSession{dead}); !reflect.DeepEqual(got, []string{"10.0.0.1:3260"}) {
		t.Errorf("portalsForLogin with the session logged in = %v, want it kept", got)
	}
}

func sessionsOn(portals ...string) []iscsiSession {
	sessions := []iscsiSession{}
	for _, portal := range portals {
		sessions = append(sessions, iscsiSession{Portal: portal, Iqn: testIqn})
	}
	return sessions
}

// The volume was attached before dataHosts was set. Logging in through the data
// portal too gives the LUN a second, unrelated disk, and the unstage then skips
// its flush because it cannot pick one. Seen on a PAS7700.
func TestAnAttachedTargetStaysOnThePortalItIsOn(t *testing.T) {
	got := portalsForLogin([]string{"10.0.1.1:3260"}, sessionsOn("10.0.0.1:3260"))
	want := []string{"10.0.0.1:3260"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("portalsForLogin = %v, want %v", got, want)
	}
}

func TestLoginUsesTheWantedPortalsWhenNothingIsLoggedIn(t *testing.T) {
	want := []string{"10.0.1.1:3260", "10.0.2.1:3260"}
	if got := portalsForLogin(want, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("portalsForLogin = %v, want %v", got, want)
	}
}

// One of two multipath paths dropped: the missing one must still be logged in
// again, so being partly on the wanted portals must not freeze the set.
func TestAMissingPathIsStillRestored(t *testing.T) {
	want := []string{"10.0.1.1:3260", "10.0.2.1:3260"}
	if got := portalsForLogin(want, sessionsOn("10.0.1.1:3260")); !reflect.DeepEqual(got, want) {
		t.Errorf("portalsForLogin = %v, want %v", got, want)
	}
}
