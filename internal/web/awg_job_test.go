package web

import (
	"context"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
)

func TestAWGStartStopReturnsJob(t *testing.T) {
	oldBase, oldDev := app.Base, app.Dev
	app.Base, app.Dev = t.TempDir(), true
	app.ReloadSettings()
	t.Cleanup(func() { app.Base, app.Dev = oldBase, oldDev; app.ReloadSettings() })
	const name = "qa_job_tunnel"
	const conf = "[Interface]\nPrivateKey = synthetic\nAddress = 192.0.2.2\n[Peer]\nPublicKey = synthetic\nEndpoint = 192.0.2.1:1234\nAllowedIPs = 192.0.2.0/24\n"
	if err := awg.SaveConf(name, conf); err != nil {
		t.Fatal(err)
	}
	before, err := awg.GetConf(name)
	if err != nil {
		t.Fatal(err)
	}
	registerAll()
	for _, action := range []string{"start", "stop"} {
		res, err := routes["awg_tunnel"](context.Background(), Args{"name": name, "action": action})
		if err != nil {
			t.Fatal(err)
		}
		m, ok := res.(M)
		if !ok || m["job"] == nil {
			t.Fatalf("%s: expected background job, got %v", action, res)
		}
		jobName, ok := m["job"].(string)
		if !ok || jobName == "" {
			t.Fatalf("bad handle %v", m)
		}
		limit := time.Now().Add(3 * time.Second)
		for {
			st := app.JobState(jobName)
			if st.Exists && !st.Running {
				if st.Failed {
					t.Fatalf("%s: %s", action, st.Error)
				}
				break
			}
			if time.Now().After(limit) {
				t.Fatalf("%s: job hung", action)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if after, err := awg.GetConf(name); err != nil || after != before {
			t.Fatal("start/stop changed the configuration")
		}
		for _, x := range awg.Tunnels() {
			if x.Name == name && x.Running != (action == "start") {
				t.Fatalf("%s: wrong observed state %+v", action, x)
			}
		}
	}
}

func TestAWGMutationGuard(t *testing.T) {
	oldBase := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = oldBase; app.ReloadSettings() })
	registerAll()
	entered, release := make(chan struct{}), make(chan struct{})
	if err := app.StartJob(awg.MutationJob, "fake AWG operation", func(j *app.Job) error { close(entered); <-release; return nil }); err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(release)
		deadline := time.Now().Add(2 * time.Second)
		for app.JobState(awg.MutationJob).Running && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	}()
	<-entered
	for _, tc := range []struct {
		route string
		args  Args
	}{
		{"awg_tunnel", Args{"name": "qa", "action": "start"}},
		{"awg_tunnel", Args{"name": "qa", "action": "stop"}},
		{"awg_tunnel", Args{"name": "qa", "action": "delete"}},
		{"awg_tunnel", Args{"name": "qa", "action": "full_on"}},
		{"awg_tunnel", Args{"name": "qa", "action": "full_off"}},
		{"awg_conf_set", Args{"name": "qa", "content": "synthetic"}},
		{"awg_client", Args{"action": "remove"}},
		{"warp_generate", Args{}},
	} {
		t.Run(tc.route+tc.args.S("action"), func(t *testing.T) {
			res, err := routes[tc.route](context.Background(), tc.args)
			if err == nil || res != nil {
				t.Fatalf("parallel mutation allowed: %v %v", res, err)
			}
		})
	}
}

func TestAWGMutationImmediateAckAndCancel(t *testing.T) {
	oldBase := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = oldBase; app.ReloadSettings() })
	entered := make(chan struct{})
	type answer struct {
		res any
		err error
	}
	result := make(chan answer, 1)
	go func() {
		res, err := awgMutation(context.Background(), "fake operation", func(j *app.Job) error { close(entered); <-j.Ctx().Done(); return nil })
		result <- answer{res, err}
	}()
	var handle string
	select {
	case r := <-result:
		if r.err != nil {
			t.Fatalf("ack: %+v", r)
		}
		handle, _ = r.res.(M)["job"].(string)
		if handle == "" || handle == awg.MutationJob {
			t.Fatal("expected immutable instance handle")
		}
		defer app.CancelJob(handle)
	case <-time.After(time.Second):
		t.Fatal("API waited for the pending operation")
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("worker not started")
	}
	if !app.CancelJob(handle) {
		t.Fatal("cancel failed")
	}
	limit := time.Now().Add(2 * time.Second)
	for {
		st := app.JobState(handle)
		if st.Exists && !st.Running {
			if !st.Failed {
				t.Fatal("cancelled operation reported success")
			}
			break
		}
		if time.Now().After(limit) {
			t.Fatal("cancel hung")
		}
		time.Sleep(time.Millisecond)
	}
}
