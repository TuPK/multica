package zalo

// Inbound media: the engine.MediaResolver for Zalo. An image message carries a
// photo_url; ResolveMedia runs off the acknowledgement path and carries the file
// from that URL into object storage, writing an intent-ledger row before the
// upload so a crash anywhere leaves something the reconciler settles. This is
// telegram/media_ingest.go with Zalo's one difference: the file is a plain URL
// on Zalo's own host, fetched without any credential.
//
// The URL arrived in an event, so it is treated as untrusted. The connection is
// guarded, not only the text of the URL: see refuseNonPublic.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// maxMediaBytes bounds one downloaded file. It is Delegora's own limit; Zalo does
// not document one for photos.
const maxMediaBytes = 20 << 20

const (
	mediaDownloadTimeout = 30 * time.Second
	mediaNoticeTimeout   = 5 * time.Second
	maxMediaRedirects    = 3
)

// objectStore is the slice of storage.Storage the resolver writes with.
type objectStore interface {
	Upload(ctx context.Context, key string, data []byte, contentType string, filename string) (string, error)
	ObjectURL(key string) string
}

type mediaResolver struct {
	storage  objectStore
	ledger   engine.MediaIntentLedger
	deps     ChannelDeps
	client   *http.Client
	checkURL func(rawURL string) error
}

var _ engine.MediaResolver = (*mediaResolver)(nil)

// NewMediaResolver builds the production resolver: it fetches only from public
// HTTPS hosts and refuses to connect to a private or loopback address.
func NewMediaResolver(storage objectStore, ledger engine.MediaIntentLedger, deps ChannelDeps) engine.MediaResolver {
	return newMediaResolver(storage, ledger, deps, newGuardedMediaClient(), requirePublicHTTPS)
}

// newMediaResolver is NewMediaResolver with its two network guards injectable,
// which tests need because an httptest server is plain HTTP on loopback.
func newMediaResolver(storage objectStore, ledger engine.MediaIntentLedger, deps ChannelDeps, client *http.Client, checkURL func(string) error) engine.MediaResolver {
	return &mediaResolver{storage: storage, ledger: ledger, deps: deps, client: client, checkURL: checkURL}
}

func (r *mediaResolver) HasMedia(msg channel.InboundMessage) bool {
	raw, err := decodeZaloRaw(msg)
	return err == nil && len(raw.Media) > 0
}

func (r *mediaResolver) ResolveMedia(ctx context.Context, inst engine.ResolvedInstallation, _ engine.ResolvedIdentity, _ pgtype.UUID, chatMessageID pgtype.UUID, msg channel.InboundMessage) channel.InboundMessage {
	raw, err := decodeZaloRaw(msg)
	if err != nil || len(raw.Media) == 0 {
		return msg
	}
	failed := false
	for i, m := range raw.Media {
		ref, err := r.ingest(ctx, inst, chatMessageID, i, m)
		if err != nil {
			r.logger().WarnContext(ctx, "zalo media: file skipped", "message_id", msg.MessageID, "error", err)
			failed = true
			continue
		}
		msg.MediaRefs = append(msg.MediaRefs, ref)
	}
	if failed {
		r.notifyUnavailable(ctx, inst, msg)
	}
	return msg
}

func (r *mediaResolver) logger() *slog.Logger { return r.deps.logger() }

// notifyUnavailable tells the sender the picture did not make it, so the
// placeholder the agent is left with is not mistaken for something it saw. Best
// effort, on its own short budget: the failure may be the fetch context running
// out.
func (r *mediaResolver) notifyUnavailable(ctx context.Context, inst engine.ResolvedInstallation, msg channel.InboundMessage) {
	row, ok := inst.Platform.(db.ChannelInstallation)
	if !ok {
		return
	}
	creds, err := decodeCredentials(row.Config, r.deps.Decrypt)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mediaNoticeTimeout)
	defer cancel()
	api := newAPIClient(r.deps.APIBase, creds.BotToken, r.deps.HTTPClient)
	if _, err := api.SendMessage(ctx, msg.Source.ChatID, msgMediaUnavailable); err != nil {
		r.logger().WarnContext(ctx, "zalo media: unavailable notice failed", "message_id", msg.MessageID, "error", err)
	}
}

// ingest carries one file from Zalo to object storage. The intent row goes first:
// from that point every failure leaves a row the reconciler settles, and nothing
// here deletes anything.
func (r *mediaResolver) ingest(ctx context.Context, inst engine.ResolvedInstallation, chatMessageID pgtype.UUID, index int, m inboundMedia) (channel.MediaRef, error) {
	if err := r.checkURL(m.URL); err != nil {
		return channel.MediaRef{}, err
	}
	key := mediaObjectKey(inst, chatMessageID, index, m)
	link := r.storage.ObjectURL(key)
	owned, err := r.ledger.RecordPendingMediaObject(ctx, engine.RecordPendingMediaObjectParams{
		StorageKey:     key,
		WorkspaceID:    inst.WorkspaceID,
		ChatMessageID:  chatMessageID,
		StorageURL:     link,
		InstallationID: inst.ID,
	})
	if err != nil {
		return channel.MediaRef{}, fmt.Errorf("record media intent: %w", err)
	}
	if !owned {
		return channel.MediaRef{}, errors.New("media key owned by reconciler")
	}
	data, contentType, err := r.download(ctx, m.URL)
	if err != nil {
		return channel.MediaRef{}, err
	}
	filename := "zalo-image" + mediaExtension(contentType)
	if _, err := r.storage.Upload(ctx, key, data, contentType, filename); err != nil {
		return channel.MediaRef{}, fmt.Errorf("upload file: %w", err)
	}
	return channel.MediaRef{
		Type:       m.Kind,
		StorageKey: key,
		StorageURL: link,
		Filename:   filename,
		MimeType:   contentType,
		SizeBytes:  int64(len(data)),
	}, nil
}

// download fetches rawURL and returns its bytes and image content type. The error
// text carries neither the URL (it may hold a signed token) nor the body.
func (r *mediaResolver) download(ctx context.Context, rawURL string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, mediaDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", errors.New("build media request failed")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, "", errors.New("media download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("media download answered HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaBytes+1))
	if err != nil {
		return nil, "", errors.New("media download interrupted")
	}
	if len(data) > maxMediaBytes {
		return nil, "", fmt.Errorf("media is larger than %d MiB", maxMediaBytes>>20)
	}
	contentType := imageContentType(resp.Header.Get("Content-Type"), data)
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", fmt.Errorf("media is %q, not an image", contentType)
	}
	return data, contentType, nil
}

// imageContentType prefers the declared type and sniffs the bytes when the host
// declares nothing useful.
func imageContentType(declared string, data []byte) string {
	ct := strings.ToLower(strings.TrimSpace(declared))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	if ct != "" && ct != "application/octet-stream" {
		return ct
	}
	sniff := data
	if len(sniff) > 512 {
		sniff = sniff[:512]
	}
	ct = http.DetectContentType(sniff)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct
}

func mediaExtension(contentType string) string {
	switch contentType {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	if exts, err := mime.ExtensionsByType(contentType); err == nil && len(exts) > 0 {
		return exts[0]
	}
	return ""
}

// mediaObjectKey is keyed by the chat message the object binds to and the file's
// position in it, so a reclaimed dedup claim that ingests one message twice does
// not run into the first ingest's ledger row.
func mediaObjectKey(inst engine.ResolvedInstallation, chatMessageID pgtype.UUID, index int, m inboundMedia) string {
	sum := sha256.Sum256([]byte(util.UUIDToString(chatMessageID) + "\x00" + strconv.Itoa(index) + "\x00" + m.URL))
	return path.Join("workspaces", util.UUIDToString(inst.WorkspaceID), "zalo", util.UUIDToString(inst.ID), hex.EncodeToString(sum[:]))
}

// ---- network guard ----

// requirePublicHTTPS accepts only an https URL with a host name or a public
// address, and no credentials in it.
func requirePublicHTTPS(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("media URL is not a plain https URL")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errors.New("media URL points at a local host")
	}
	if addr, err := netip.ParseAddr(host); err == nil && !isPublicAddr(addr) {
		return errors.New("media URL points at a non-public address")
	}
	return nil
}

var carrierGradeNAT = netip.MustParsePrefix("100.64.0.0/10")

// isPublicAddr is false for loopback, private, link-local, multicast,
// unspecified and carrier-grade NAT space (where a tailnet lives), after
// unwrapping an IPv4-mapped IPv6 address.
func isPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsGlobalUnicast() && !addr.IsPrivate() && !carrierGradeNAT.Contains(addr)
}

// refuseNonPublic is a net.Dialer Control: it runs against the address actually
// being connected to, on every connection and every redirect hop, so a host name
// that resolves to a private address, or a redirect to one, is refused too.
func refuseNonPublic(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("media address unreadable")
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !isPublicAddr(addr) {
		return errors.New("media host resolves to a non-public address")
	}
	return nil
}

func newGuardedMediaClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: refuseNonPublic}
	return &http.Client{
		Timeout:   mediaDownloadTimeout,
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxMediaRedirects {
				return errors.New("too many redirects")
			}
			return requirePublicHTTPS(req.URL.String())
		},
	}
}
