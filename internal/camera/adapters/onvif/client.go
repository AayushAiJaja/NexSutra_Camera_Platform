package onvif

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"isp_management_abstraction/internal/adapters"
)

const maxSOAPResponseBytes = 2 << 20

type credentials struct{ Username, Password string }

type serviceEndpoints struct {
	Media, PTZ, Events, Imaging string
}

type deviceInformation struct {
	Manufacturer, Model, Firmware, Serial, HardwareID string
}

type profileInformation struct {
	Token, Name, Encoding string
	Width, Height         uint32
	FrameRate             float64
}

// client implements only the bounded, read-only ONVIF operations needed by
// Phase 3C.1. It intentionally has no public arbitrary-SOAP call method.
type client struct {
	endpoint    string
	credentials credentials
	http        *http.Client
	now         func() time.Time
}

func newClient(endpoint, username, password string, timeout time.Duration) (*client, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF device", errors.New("endpoint must be an absolute HTTP(S) URL without embedded credentials, query, or fragment"))
	}
	if timeout <= 0 {
		return nil, adapters.NewError(adapters.ErrorConfiguration, "configure ONVIF device", errors.New("positive request timeout is required"))
	}
	return &client{endpoint: parsed.String(), credentials: credentials{username, password}, http: &http.Client{Timeout: timeout, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (c *client) getDeviceInformation(ctx context.Context) (deviceInformation, error) {
	node, err := c.call(ctx, c.endpoint, "http://www.onvif.org/ver10/device/wsdl/GetDeviceInformation", "tds", "http://www.onvif.org/ver10/device/wsdl", "<tds:GetDeviceInformation/>")
	if err != nil {
		return deviceInformation{}, err
	}
	response := findNode(node, "GetDeviceInformationResponse")
	if response == nil {
		return deviceInformation{}, adapters.NewError(adapters.ErrorInvalidResponse, "read ONVIF device information", errors.New("response element is missing"))
	}
	return deviceInformation{Manufacturer: childText(response, "Manufacturer"), Model: childText(response, "Model"), Firmware: childText(response, "FirmwareVersion"), Serial: childText(response, "SerialNumber"), HardwareID: childText(response, "HardwareId")}, nil
}

func (c *client) getCapabilities(ctx context.Context) (serviceEndpoints, error) {
	body := `<tds:GetCapabilities><tds:Category>All</tds:Category></tds:GetCapabilities>`
	node, err := c.call(ctx, c.endpoint, "http://www.onvif.org/ver10/device/wsdl/GetCapabilities", "tds", "http://www.onvif.org/ver10/device/wsdl", body)
	if err != nil {
		return serviceEndpoints{}, err
	}
	response := findNode(node, "GetCapabilitiesResponse")
	if response == nil {
		return serviceEndpoints{}, adapters.NewError(adapters.ErrorInvalidResponse, "read ONVIF capabilities", errors.New("response element is missing"))
	}
	capabilities := findNode(response, "Capabilities")
	if capabilities == nil {
		return serviceEndpoints{}, adapters.NewError(adapters.ErrorInvalidResponse, "read ONVIF capabilities", errors.New("capabilities element is missing"))
	}
	result := serviceEndpoints{}
	for _, item := range []struct {
		name   string
		target *string
	}{{"Media", &result.Media}, {"PTZ", &result.PTZ}, {"Events", &result.Events}, {"Imaging", &result.Imaging}} {
		raw := serviceXAddr(capabilities, item.name)
		if raw == "" {
			continue
		}
		resolved, resolveErr := c.resolveServiceEndpoint(raw)
		if resolveErr != nil {
			return serviceEndpoints{}, adapters.NewError(adapters.ErrorInvalidResponse, "validate ONVIF service endpoint", errors.New("camera advertised a service outside its configured origin"))
		}
		*item.target = resolved
	}
	return result, nil
}

func (c *client) resolveServiceEndpoint(value string) (string, error) {
	base, err := url.Parse(c.endpoint)
	if err != nil {
		return "", err
	}
	service, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return "", err
	}
	if !service.IsAbs() {
		service = base.ResolveReference(service)
	}
	if !sameOrigin(base, service) || service.User != nil || service.RawQuery != "" || service.Fragment != "" {
		return "", errors.New("untrusted ONVIF service endpoint")
	}
	return service.String(), nil
}

func sameOrigin(a, b *url.URL) bool {
	if !strings.EqualFold(a.Scheme, b.Scheme) || !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	effectivePort := func(u *url.URL) string {
		if port := u.Port(); port != "" {
			return port
		}
		switch strings.ToLower(u.Scheme) {
		case "http":
			return "80"
		case "https":
			return "443"
		default:
			return ""
		}
	}
	return effectivePort(a) == effectivePort(b)
}

func (c *client) getProfiles(ctx context.Context, endpoint string) ([]profileInformation, error) {
	body := `<trt:GetProfiles/>`
	node, err := c.call(ctx, endpoint, "http://www.onvif.org/ver10/media/wsdl/GetProfiles", "trt", "http://www.onvif.org/ver10/media/wsdl", body)
	if err != nil {
		return nil, err
	}
	response := findNode(node, "GetProfilesResponse")
	if response == nil {
		return nil, adapters.NewError(adapters.ErrorInvalidResponse, "read ONVIF media profiles", errors.New("response element is missing"))
	}
	var profiles []profileInformation
	for _, p := range descendants(response, "Profiles") {
		profile := profileInformation{Token: attribute(p, "token"), Name: childText(p, "Name")}
		if encoder := findNode(p, "VideoEncoderConfiguration"); encoder != nil {
			profile.Encoding = childText(encoder, "Encoding")
			if resolution := findNode(encoder, "Resolution"); resolution != nil {
				profile.Width, _ = parseUint(childText(resolution, "Width"))
				profile.Height, _ = parseUint(childText(resolution, "Height"))
			}
			if rate := findNode(encoder, "RateControl"); rate != nil {
				profile.FrameRate, _ = parseFloat(childText(rate, "FrameRateLimit"))
			}
		}
		profiles = append(profiles, profile)
	}
	return profiles, nil
}

func (c *client) call(ctx context.Context, endpoint, action, prefix, namespace, operation string) (*xmlNode, error) {
	message, err := soapEnvelope(c.credentials, prefix, namespace, operation, c.now())
	if err != nil {
		return nil, adapters.NewError(adapters.ErrorInternal, "build ONVIF read request", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(message))
	if err != nil {
		return nil, adapters.NewError(adapters.ErrorConfiguration, "build ONVIF request", errors.New("invalid configured endpoint"))
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="`+action+`"`)
	req.Header.Set("SOAPAction", `"`+action+`"`)
	response, err := c.http.Do(req)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, adapters.NewError(adapters.ErrorTimeout, "call ONVIF read operation", errors.New("device request timed out"))
		}
		return nil, adapters.NewError(adapters.ErrorSourceUnavailable, "call ONVIF read operation", errors.New("device could not be reached"))
	}
	defer response.Body.Close()
	limited := io.LimitReader(response.Body, maxSOAPResponseBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, adapters.NewError(adapters.ErrorInvalidResponse, "read ONVIF response", errors.New("response body could not be read"))
	}
	if len(data) > maxSOAPResponseBytes {
		return nil, adapters.NewError(adapters.ErrorInvalidResponse, "read ONVIF response", errors.New("response exceeds size limit"))
	}
	switch response.StatusCode {
	case http.StatusUnauthorized:
		return nil, adapters.NewError(adapters.ErrorAuthentication, "call ONVIF read operation", errors.New("camera rejected configured credentials"))
	case http.StatusForbidden:
		return nil, adapters.NewError(adapters.ErrorAuthorization, "call ONVIF read operation", errors.New("camera denied the configured read operation"))
	case http.StatusNotFound:
		return nil, adapters.NewError(adapters.ErrorNotFound, "call ONVIF read operation", errors.New("configured ONVIF service was not found"))
	case http.StatusTooManyRequests:
		return nil, adapters.NewError(adapters.ErrorRateLimited, "call ONVIF read operation", errors.New("camera rate limited the read operation"))
	}
	root, parseErr := parseXML(data)
	if parseErr != nil {
		return nil, adapters.NewError(adapters.ErrorInvalidResponse, "parse ONVIF response", errors.New("camera returned malformed SOAP XML"))
	}
	if fault := findNode(root, "Fault"); fault != nil {
		category := classifySOAPFault(fault)
		slog.Warn("ONVIF source returned SOAP fault", "category", category, "fault_code", safeFaultCode(fault))
		return nil, adapters.NewError(category, "call ONVIF read operation", errors.New("camera rejected the ONVIF request with a SOAP fault"))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, adapters.NewError(adapters.ErrorSourceUnavailable, "call ONVIF read operation", fmt.Errorf("camera returned HTTP status %d", response.StatusCode))
	}
	return root, nil
}

func safeFaultCode(fault *xmlNode) string {
	code := findNode(fault, "Code")
	if code == nil {
		return "unspecified"
	}
	values := descendants(code, "Value")
	var parts []string
	for _, value := range values {
		text := strings.TrimSpace(value.Text)
		var safe strings.Builder
		for _, r := range text {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("_:.-", r) {
				safe.WriteRune(r)
			}
			if safe.Len() >= 80 {
				break
			}
		}
		if safe.Len() > 0 {
			parts = append(parts, safe.String())
		}
	}
	if len(parts) == 0 {
		return "unspecified"
	}
	return strings.Join(parts, "/")
}

// classifySOAPFault maps common WS-Security and SOAP fault labels into the
// adapter taxonomy. Fault text is deliberately not returned or logged because
// device implementations may include sensitive request details in it.
func classifySOAPFault(fault *xmlNode) adapters.ErrorCategory {
	text := strings.ToLower(xmlNodeText(fault))
	switch {
	case strings.Contains(text, "failedauthentication"),
		strings.Contains(text, "failed authentication"),
		strings.Contains(text, "invalidsecurity"),
		strings.Contains(text, "security token"),
		strings.Contains(text, "notauthorized"),
		strings.Contains(text, "not authorized"),
		strings.Contains(text, "unauthorized"),
		strings.Contains(text, "authentication"):
		return adapters.ErrorAuthentication
	case strings.Contains(text, "accessdenied"),
		strings.Contains(text, "access denied"),
		strings.Contains(text, "permission denied"):
		return adapters.ErrorAuthorization
	case strings.Contains(text, "actionsnotsupported"),
		strings.Contains(text, "action not supported"),
		strings.Contains(text, "notimplemented"),
		strings.Contains(text, "not implemented"),
		strings.Contains(text, "unsupported"):
		return adapters.ErrorUnsupported
	default:
		return adapters.ErrorInvalidResponse
	}
}

func xmlNodeText(node *xmlNode) string {
	if node == nil {
		return ""
	}
	var result strings.Builder
	result.WriteString(node.Text)
	for _, child := range node.Children {
		result.WriteByte(' ')
		result.WriteString(xmlNodeText(child))
	}
	return result.String()
}

func soapEnvelope(auth credentials, prefix, namespace, operation string, now time.Time) (string, error) {
	var header strings.Builder
	if auth.Username != "" || auth.Password != "" {
		nonce := make([]byte, 20)
		if _, err := rand.Read(nonce); err != nil {
			return "", err
		}
		created := now.UTC().Format(time.RFC3339Nano)
		digest := sha1.Sum(append(append(append([]byte(nil), nonce...), []byte(created)...), []byte(auth.Password)...))
		escape := func(value string) (string, error) {
			var escaped strings.Builder
			if err := xml.EscapeText(&escaped, []byte(value)); err != nil {
				return "", err
			}
			return escaped.String(), nil
		}
		username, err := escape(auth.Username)
		if err != nil {
			return "", err
		}
		nonceText, err := escape(base64.StdEncoding.EncodeToString(nonce))
		if err != nil {
			return "", err
		}
		createdText, err := escape(created)
		if err != nil {
			return "", err
		}
		header.WriteString(`<wsse:Security s:mustUnderstand="1" xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"><wsse:UsernameToken><wsse:Username>` + username + `</wsse:Username><wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` + base64.StdEncoding.EncodeToString(digest[:]) + `</wsse:Password><wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` + nonceText + `</wsse:Nonce><wsu:Created>` + createdText + `</wsu:Created></wsse:UsernameToken></wsse:Security>`)
	}
	return `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:` + prefix + `="` + namespace + `"><s:Header>` + header.String() + `</s:Header><s:Body>` + operation + `</s:Body></s:Envelope>`, nil
}

type xmlNode struct {
	Name     string
	Text     string
	Attrs    []xml.Attr
	Children []*xmlNode
}

func parseXML(data []byte) (*xmlNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		if start, ok := token.(xml.StartElement); ok {
			return readNode(decoder, start)
		}
	}
}

func readNode(decoder *xml.Decoder, start xml.StartElement) (*xmlNode, error) {
	node := &xmlNode{Name: start.Name.Local, Attrs: start.Attr}
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			child, err := readNode(decoder, value)
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, child)
		case xml.CharData:
			node.Text += string(value)
		case xml.EndElement:
			if value.Name == start.Name {
				return node, nil
			}
		}
	}
}

func findNode(node *xmlNode, name string) *xmlNode {
	if node == nil {
		return nil
	}
	if node.Name == name {
		return node
	}
	for _, child := range node.Children {
		if found := findNode(child, name); found != nil {
			return found
		}
	}
	return nil
}
func descendants(node *xmlNode, name string) []*xmlNode {
	var result []*xmlNode
	if node == nil {
		return result
	}
	if node.Name == name {
		result = append(result, node)
	}
	for _, child := range node.Children {
		result = append(result, descendants(child, name)...)
	}
	return result
}
func childText(node *xmlNode, name string) string {
	if node == nil {
		return ""
	}
	for _, child := range node.Children {
		if child.Name == name {
			return strings.TrimSpace(child.Text)
		}
	}
	return ""
}
func attribute(node *xmlNode, name string) string {
	if node != nil {
		for _, attr := range node.Attrs {
			if attr.Name.Local == name {
				return strings.TrimSpace(attr.Value)
			}
		}
	}
	return ""
}
func serviceXAddr(root *xmlNode, service string) string {
	serviceNode := findNode(root, service)
	if serviceNode == nil {
		return ""
	}
	return childText(serviceNode, "XAddr")
}
func parseUint(value string) (uint32, error) {
	var result uint32
	_, err := fmt.Sscanf(strings.TrimSpace(value), "%d", &result)
	return result, err
}
func parseFloat(value string) (float64, error) {
	var result float64
	_, err := fmt.Sscanf(strings.TrimSpace(value), "%f", &result)
	return result, err
}
