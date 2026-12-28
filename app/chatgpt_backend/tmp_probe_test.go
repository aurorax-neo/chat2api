package chatgpt_backend

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"testing"

	"chat2api/app/browserfp"
	"chat2api/app/common"
	"chat2api/app/turnstile"

	"github.com/aurorax-neo/tls_client_httpi"
	"github.com/aurorax-neo/tls_client_httpi/tls_client"
)

func TestLiveSentinelProbe(t *testing.T) {
	_ = browserfp.Get()
	c := &Client{
		BaseURL:   "https://chatgpt.com",
		UserAgent: common.GetUa(),
		DeviceID:  "11111111-2222-4333-8444-555555555555",
		SessionID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		ChatURL:   "https://chatgpt.com/backend-anon/conversation",
		HTTP:      tls_client.NewClient(tls_client.NewClientOptions(300, common.GetClientProfile())),
	}
	if err := c.HTTP.SetProxy("http://127.0.0.1:7890"); err != nil {
		t.Fatal(err)
	}
	c.Pow = Resources{DataBuild: browserfp.DefaultBuildID}
	reqTok := RequirementsTokenNonce2(c.UserAgent, c.DeviceID, c.Pow)
	prepare, err := c.sentinelPrepare(reqTok)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("prepare persona=%s force_login=%v so.required=%v turnstile.required=%v dx_len=%d proof=%v", prepare.Persona, prepare.ForceLogin, prepare.So.Required, prepare.Turnstile.Required, len(prepare.Turnstile.Dx), prepare.ProofWork)
	if prepare.Turnstile.Dx != "" {
		raw, _ := base64.StdEncoding.DecodeString(prepare.Turnstile.Dx)
		keyb := []byte(reqTok)
		xored := make([]byte, len(raw))
		for i := range raw {
			xored[i] = raw[i] ^ keyb[i%len(keyb)]
		}
		t.Logf("dx xored head=%q", string(xored[:min(240, len(xored))]))
		out, err := turnstile.SolveDX(reqTok, prepare.Turnstile.Dx)
		t.Logf("SolveDX len=%d err=%v", len(out), err)
	}
	// finalize attempt
	fin, err := c.sentinelFinalize(prepare.PrepareToken, "", "")
	if err != nil {
		t.Logf("finalize err=%v", err)
	} else {
		t.Logf("finalize token len=%d expire=%d", len(fin.Token), fin.ExpireAfter)
	}
	// print model list behavior
	_ = bytes.NewReader
	_ = json.Marshal
	_ = io.ReadAll
	_ = tls_client_httpi.POST
}
