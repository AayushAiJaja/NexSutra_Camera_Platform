package cameralink

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// whipPublisher forwards received RTP packets to MediaMTX using its WHIP
// publishing API. No media is transcoded or routed through the middleware.
type whipPublisher struct {
	pc        *webrtc.PeerConnection
	video     *webrtc.TrackLocalStaticRTP
	audio     *webrtc.TrackLocalStaticRTP
	client    *http.Client
	delete    string
	closeOnce sync.Once
	closeFn   func()
}

func newWHIPPublisher(ctx context.Context, base, path string, credentials ...string) (*whipPublisher, error) {
	return newWHIPPublisherWithVideoCodec(ctx, base, path, videoCodecVP8, credentials...)
}

func newWHIPPublisherWithVideoCodec(ctx context.Context, base, path string, codec videoCodec, credentials ...string) (*whipPublisher, error) {
	if path == "" || strings.Contains(path, "/") {
		return nil, errors.New("invalid configured media path")
	}
	var engine *webrtc.MediaEngine
	if codec == videoCodecH264 {
		var err error
		engine, err = newH264MediaEngine(90000, h264SDPFmtpLine)
		if err != nil {
			return nil, err
		}
	} else if codec == videoCodecVP8 {
		engine = defaultMediaEngine()
	} else {
		return nil, errors.New("unsupported WHIP video codec")
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(engine))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, err
	}
	videoCapability := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}
	if codec == videoCodecH264 {
		videoCapability = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: h264SDPFmtpLine}
	}
	video, err := webrtc.NewTrackLocalStaticRTP(videoCapability, "video", "camera")
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	audio, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, "audio", "camera")
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	if _, err = pc.AddTrack(video); err != nil {
		_ = pc.Close()
		return nil, err
	}
	if _, err = pc.AddTrack(audio); err != nil {
		_ = pc.Close()
		return nil, err
	}
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	select {
	case <-gathered:
	case <-ctx.Done():
		_ = pc.Close()
		return nil, ctx.Err()
	}
	endpoint := strings.TrimRight(base, "/") + "/" + url.PathEscape(path) + "/whip"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(pc.LocalDescription().SDP))
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	request.Header.Set("Content-Type", "application/sdp")
	if len(credentials) == 2 && credentials[0] != "" && credentials[1] != "" {
		request.SetBasicAuth(credentials[0], credentials[1])
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if len(body) > 1<<20 {
		_ = pc.Close()
		return nil, errors.New("MediaMTX WHIP answer is too large")
	}
	if err != nil || response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = pc.Close()
		return nil, errors.New("MediaMTX rejected WHIP publication")
	}
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(body)}); err != nil {
		_ = pc.Close()
		return nil, err
	}
	location := response.Header.Get("Location")
	if location != "" {
		if resolved, e := response.Location(); e == nil {
			location = resolved.String()
		}
	}
	return &whipPublisher{pc: pc, video: video, audio: audio, client: client, delete: location}, nil
}

func defaultMediaEngine() *webrtc.MediaEngine {
	m := &webrtc.MediaEngine{}
	_ = m.RegisterDefaultCodecs()
	return m
}

func (p *whipPublisher) close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		if p.closeFn != nil {
			p.closeFn()
		}
		if p.delete != "" && p.client != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			request, err := http.NewRequestWithContext(ctx, http.MethodDelete, p.delete, nil)
			if err == nil {
				response, e := p.client.Do(request)
				if e == nil {
					_ = response.Body.Close()
				}
			}
			cancel()
		}
		if p.pc != nil {
			_ = p.pc.Close()
		}
	})
}

func (p *whipPublisher) write(track *webrtc.TrackLocalStaticRTP, packet *rtp.Packet) error {
	return track.WriteRTP(packet)
}
