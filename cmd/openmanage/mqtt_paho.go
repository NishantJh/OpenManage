package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strconv"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/eclipse/paho.mqtt.golang/packets"
)

// The MQTT client is the Eclipse Paho Go client rather than hand-written protocol code (see
// docs/wifi.md for why). It is used one-shot: connect, publish a batch with QoS 1,
// disconnect. There is no long-lived connection, no subscription and no inbound message
// handler, so the broker cannot send OpenManage anything it acts on. Paho's own loggers are
// left at their default (discarded), so no connection detail or credential reaches the log.

const (
	mqttConnectTimeout = 8 * time.Second
	mqttPublishTimeout = 20 * time.Second // whole connect-publish-disconnect cycle
)

// mqttMessage is one message to publish. An empty payload with Retain clears a retained topic.
type mqttMessage struct {
	Topic   string
	Payload []byte
	Retain  bool
}

// mqttConfig is everything needed to reach a broker. It holds the plain credentials, so it is
// built just before use and never stored, logged or returned.
type mqttConfig struct {
	Host     string
	Port     int
	TLS      bool
	CAPEM    string
	Username string
	Password string
}

// mqttPublisher sends a batch of messages to a broker. Tests replace it with a fake.
type mqttPublisher interface {
	Publish(ctx context.Context, cfg mqttConfig, msgs []mqttMessage) error
}

// Errors a publisher returns. Their text is shown in the UI, so it is fixed and holds nothing
// from the broker or the credentials.
var (
	errMQTTConnect = errors.New("could not connect to the broker")
	errMQTTTLS     = errors.New("the TLS handshake with the broker failed (check the certificate and the CA)")
	errMQTTAuth    = errors.New("the broker refused the username or password")
	errMQTTTimeout = errors.New("the broker did not answer in time")
	errMQTTPublish = errors.New("the broker did not accept the messages")
)

// mqttStatusMessage is the text shown for a failed publish.
func mqttStatusMessage(err error) string {
	for _, known := range []error{errMQTTConnect, errMQTTTLS, errMQTTAuth, errMQTTTimeout, errMQTTPublish} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "could not publish to the broker"
}

// classifyMQTTConnectError maps a Paho connect error to one of the fixed errors.
func classifyMQTTConnectError(err error) error {
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	var header tls.RecordHeaderError
	switch {
	case errors.Is(err, packets.ErrorRefusedBadUsernameOrPassword), errors.Is(err, packets.ErrorRefusedNotAuthorised):
		return errMQTTAuth
	case errors.As(err, &unknownAuthority), errors.As(err, &hostname), errors.As(err, &invalid), errors.As(err, &verify), errors.As(err, &header):
		return errMQTTTLS
	case errors.Is(err, context.DeadlineExceeded):
		return errMQTTTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return errMQTTTimeout
	}
	return errMQTTConnect
}

type pahoPublisher struct{}

func (pahoPublisher) Publish(ctx context.Context, cfg mqttConfig, msgs []mqttMessage) error {
	scheme := "tcp"
	opts := paho.NewClientOptions()
	if cfg.TLS {
		scheme = "ssl"
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.Host}
		if cfg.CAPEM != "" {
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM([]byte(cfg.CAPEM)) {
				return errMQTTTLS
			}
			tlsCfg.RootCAs = pool
		}
		opts.SetTLSConfig(tlsCfg)
	}
	suffix, err := randomToken(4)
	if err != nil {
		return errMQTTConnect
	}
	opts.AddBroker(scheme + "://" + net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))).
		SetDialer(&net.Dialer{Timeout: mqttConnectTimeout, Control: refuseLinkLocalDial}).
		SetClientID("openmanage-" + suffix).
		SetCleanSession(true).
		SetAutoReconnect(false).
		SetConnectRetry(false).
		SetConnectTimeout(mqttConnectTimeout).
		SetWriteTimeout(mqttConnectTimeout).
		SetKeepAlive(30 * time.Second).
		SetPingTimeout(5 * time.Second).
		SetProtocolVersion(4)
	if cfg.Username != "" {
		opts.SetUsername(cfg.Username)
		opts.SetPassword(cfg.Password)
	}
	wait := func(t paho.Token) bool {
		d, ok := ctx.Deadline()
		if !ok {
			d = time.Now().Add(mqttPublishTimeout)
		}
		return t.WaitTimeout(time.Until(d))
	}
	client := paho.NewClient(opts)
	defer client.Disconnect(250)
	tok := client.Connect()
	if !wait(tok) {
		return errMQTTTimeout
	}
	if err := tok.Error(); err != nil {
		return classifyMQTTConnectError(err)
	}
	tokens := make([]paho.Token, 0, len(msgs))
	for _, m := range msgs {
		if ctx.Err() != nil {
			return errMQTTTimeout
		}
		tokens = append(tokens, client.Publish(m.Topic, 1, m.Retain, m.Payload))
	}
	for _, t := range tokens {
		if !wait(t) {
			return errMQTTTimeout
		}
		if t.Error() != nil {
			return errMQTTPublish
		}
	}
	return nil
}
