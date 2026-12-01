package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/cli"
)

// runAuthLoginDevice signs the CLI in with a device code. The server returns a
// short code; the user enters it on the web app, from any device. The CLI polls
// until the code is approved, so no callback reaches this machine and the login
// works over SSH.
func runAuthLoginDevice(cmd *cobra.Command) error {
	serverURL := resolveHumanServerURL(cmd)
	appURL := resolveAppURL(cmd)

	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	client := cli.NewAPIClient(serverURL, "", "")
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "unknown"
	}

	var start struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		ExpiresIn  int    `json:"expires_in"`
		Interval   int    `json:"interval"`
	}
	if err := client.PostJSON(ctx, "/api/auth/cli/device", map[string]string{"client_name": hostname}, &start); err != nil {
		return cli.WithUserMessageUnlessNetwork("Could not start sign-in with the server. Check the server with `delegora config`, then run `delegora login` again.", err)
	}

	verifyURL := appURL + "/device"
	completeURL := verifyURL + "?code=" + url.QueryEscape(start.UserCode)
	fmt.Fprintf(os.Stderr, "To sign in, open this page in a browser on any device:\n  %s\nand enter this code:\n  %s\n\n", verifyURL, start.UserCode)
	if !runningInSSHSession() {
		if err := openBrowser(completeURL); err != nil {
			fmt.Fprintln(os.Stderr, "Could not open the browser automatically; open the page above yourself.")
		}
	}
	fmt.Fprintln(os.Stderr, "Waiting for approval...")

	token, err := pollCLIDeviceToken(ctx, client, start.DeviceCode,
		time.Duration(start.Interval)*time.Second, time.Duration(start.ExpiresIn)*time.Second)
	if err != nil {
		return err
	}

	patClient := cli.NewAPIClient(serverURL, "", token)
	var me struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := patClient.GetJSON(ctx, "/api/me", &me); err != nil {
		return cli.WithUserMessageUnlessNetwork("Sign-in did not complete: the server did not accept the new credential. Run `delegora login` again.", err)
	}

	profile := resolveProfile(cmd)
	cfg, _ := cli.LoadCLIConfigForProfile(profile)
	cfg.WorkspaceID = ""
	cfg.Token = token
	cfg.ServerURL = serverURL
	cfg.AppURL = appURL
	if err := cli.SaveCLIConfigForProfile(cfg, profile); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Fprintf(os.Stderr, "Authenticated as %s (%s)\nToken saved to config.\n", me.Name, me.Email)
	return nil
}

// pollCLIDeviceToken polls the device login until the server approves it and
// returns the issued token. It stops at expiresIn, or at once on a terminal
// error from the server.
func pollCLIDeviceToken(ctx context.Context, client *cli.APIClient, deviceCode string, interval, expiresIn time.Duration) (string, error) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(expiresIn)
	for {
		time.Sleep(interval)
		var out struct {
			Token string `json:"token"`
		}
		err := client.PostJSON(ctx, "/api/auth/cli/device/token", map[string]string{"device_code": deviceCode}, &out)
		if err == nil {
			if out.Token == "" {
				return "", errors.New("sign-in returned no token; run `delegora login` again")
			}
			return out.Token, nil
		}
		switch deviceErrorCode(err) {
		case "authorization_pending":
			if time.Now().After(deadline) {
				return "", errors.New("the sign-in code expired before it was approved; run `delegora login` again")
			}
			continue
		case "expired_token":
			return "", errors.New("the sign-in code expired before it was approved; run `delegora login` again")
		case "invalid_device_code":
			return "", errors.New("this sign-in was already used or is no longer valid; run `delegora login` again")
		default:
			return "", cli.WithUserMessageUnlessNetwork("Sign-in did not complete. Run `delegora login` again.", err)
		}
	}
}

// deviceErrorCode returns the OAuth-style error name in a device login error
// response, or "" when err is not one.
func deviceErrorCode(err error) string {
	var httpErr *cli.HTTPError
	if !errors.As(err, &httpErr) {
		return ""
	}
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(httpErr.Body)), &body) != nil {
		return ""
	}
	return body.Error
}
