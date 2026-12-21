package relay

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"regexp"
	"testing"

	"github.com/KamorionLabs/aws-smtp-relay/internal/relay"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

var testData = struct {
	input *sesv2.SendEmailInput
	err   error
}{}

type mockSESClient struct{}

func (m *mockSESClient) SendEmail(ctx context.Context, input *sesv2.SendEmailInput, opts ...func(*sesv2.Options)) (
	*sesv2.SendEmailOutput,
	error,
) {
	testData.input = input
	return nil, testData.err
}

func sendHelper(
	origin net.Addr,
	from string,
	to []string,
	data []byte,
	configurationSetName *string,
	allowFromRegExp *regexp.Regexp,
	denyToRegExp *regexp.Regexp,
	arns *relay.ARNs,
	apiErr error,
) (email *sesv2.SendEmailInput, out []byte, err []byte, sendErr error) {
	outReader, outWriter, _ := os.Pipe()
	errReader, errWriter, _ := os.Pipe()
	originalOut := os.Stdout
	originalErr := os.Stderr
	defer func() {
		testData.input = nil
		testData.err = nil
		os.Stdout = originalOut
		os.Stderr = originalErr
	}()
	os.Stdout = outWriter
	os.Stderr = errWriter
	func() {
		c := Client{
			sesClient: &mockSESClient{},
			setName:   configurationSetName,
			filter:    &relay.Filter{AllowFrom: allowFromRegExp, DenyTo: denyToRegExp},
			arns:      arns,
		}
		testData.err = apiErr
		sendErr = c.Send(origin, from, to, data)
		outWriter.Close()
		errWriter.Close()
	}()
	stdout, _ := io.ReadAll(outReader)
	stderr, _ := io.ReadAll(errReader)
	return testData.input, stdout, stderr, sendErr
}

func TestSend(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	from := "alice@example.org"
	to := []string{"bob@example.org"}
	data := []byte{'T', 'E', 'S', 'T'}
	setName := ""
	input, out, err, _ := sendHelper(&origin, from, to, data, &setName, nil, nil, nil, nil)
	// FromEmailAddress stays unset so that SES keeps the From header of the
	// raw message, including its display name.
	if input.FromEmailAddress != nil {
		t.Errorf(
			"Unexpected FromEmailAddress: %s. Expected: nil",
			*input.FromEmailAddress,
		)
	}
	if len(input.Destination.ToAddresses) != 1 {
		t.Errorf(
			"Unexpected number of destinations: %d. Expected: %d",
			len(input.Destination.ToAddresses),
			1,
		)
	}
	if input.Destination.ToAddresses[0] != to[0] {
		t.Errorf(
			"Unexpected destination: %s. Expected: %s",
			input.Destination.ToAddresses[0],
			to[0],
		)
	}
	inputData := string(input.Content.Raw.Data)
	if inputData != "TEST" {
		t.Errorf("Unexpected data: %s. Expected: %s", inputData, "TEST")
	}
	if len(out) == 0 {
		t.Error("Unexpected empty stdout")
	}
	if len(err) != 0 {
		t.Errorf("Unexpected stderr: %s", err)
	}
}

func TestSendWithMultipleRecipients(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	from := "alice@example.org"
	to := []string{"bob@example.org", "charlie@example.org"}
	data := []byte{'T', 'E', 'S', 'T'}
	setName := ""
	input, out, err, _ := sendHelper(&origin, from, to, data, &setName, nil, nil, nil, nil)
	if len(input.Destination.ToAddresses) != 2 {
		t.Errorf(
			"Unexpected number of destinations: %d. Expected: %d",
			len(input.Destination.ToAddresses),
			2,
		)
	}
	if input.Destination.ToAddresses[0] != to[0] {
		t.Errorf(
			"Unexpected destination: %s. Expected: %s",
			input.Destination.ToAddresses[0],
			to[0],
		)
	}
	if len(out) == 0 {
		t.Error("Unexpected empty stdout")
	}
	if len(err) != 0 {
		t.Errorf("Unexpected stderr: %s", err)
	}
}

func TestSendWithDeniedSender(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	from := "alice@example.org"
	to := []string{"bob@example.org", "charlie@example.org"}
	data := []byte{'T', 'E', 'S', 'T'}
	setName := ""
	regexp, _ := regexp.Compile(`^admin@example\.org$`)
	input, out, err, sendErr := sendHelper(&origin, from, to, data, &setName, regexp, nil, nil, nil)
	if input != nil {
		t.Errorf(
			"Unexpected number of destinations: %d. Expected: %d",
			len(input.Destination.ToAddresses),
			0,
		)
	}
	if sendErr != relay.ErrDeniedSender {
		t.Errorf("Unexpected error: %s. Expected: %s", sendErr, relay.ErrDeniedSender)
	}
	if len(out) == 0 {
		t.Error("Unexpected empty stdout")
	}
	if len(err) != 0 {
		t.Errorf("Unexpected stderr: %s", err)
	}
}

func TestSendWithDeniedRecipient(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	from := "alice@example.org"
	to := []string{"bob@example.org", "charlie@example.org"}
	data := []byte{'T', 'E', 'S', 'T'}
	setName := ""
	regexp, _ := regexp.Compile(`^bob@example\.org$`)
	input, out, err, sendErr := sendHelper(&origin, from, to, data, &setName, nil, regexp, nil, nil)
	if len(input.Destination.ToAddresses) != 1 {
		t.Errorf(
			"Unexpected number of destinations: %d. Expected: %d",
			len(input.Destination.ToAddresses),
			1,
		)
	}
	if input.Destination.ToAddresses[0] != to[1] {
		t.Errorf(
			"Unexpected destination: %s. Expected: %s",
			input.Destination.ToAddresses[0],
			to[1],
		)
	}
	if sendErr != relay.ErrDeniedRecipients {
		t.Errorf("Unexpected error: %s. Expected: %s", sendErr, relay.ErrDeniedRecipients)
	}
	if len(out) == 0 {
		t.Error("Unexpected empty stdout")
	}
	if len(err) != 0 {
		t.Errorf("Unexpected stderr: %s", err)
	}
}

func TestSendWithApiError(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	from := "alice@example.org"
	to := []string{"bob@example.org"}
	data := []byte{'T', 'E', 'S', 'T'}
	setName := ""
	apiErr := errors.New("API failure")
	input, out, err, sendErr := sendHelper(&origin, from, to, data, &setName, nil, nil, nil, apiErr)
	// FromEmailAddress stays unset so that SES keeps the From header of the
	// raw message, including its display name.
	if input.FromEmailAddress != nil {
		t.Errorf(
			"Unexpected FromEmailAddress: %s. Expected: nil",
			*input.FromEmailAddress,
		)
	}
	if len(input.Destination.ToAddresses) != 1 {
		t.Errorf(
			"Unexpected number of destinations: %d. Expected: %d",
			len(input.Destination.ToAddresses),
			1,
		)
	}
	if input.Destination.ToAddresses[0] != to[0] {
		t.Errorf(
			"Unexpected destination: %s. Expected: %s",
			input.Destination.ToAddresses[0],
			to[0],
		)
	}
	inputData := string(input.Content.Raw.Data)
	if inputData != "TEST" {
		t.Errorf("Unexpected data: %s. Expected: %s", inputData, "TEST")
	}
	if sendErr != apiErr {
		t.Errorf("Send did not report API error: %s. Expected: %s", sendErr, apiErr)
	}
	if len(out) == 0 {
		t.Error("Unexpected empty stdout")
	}
	if len(err) != 0 {
		t.Errorf("Unexpected stderr: %s", err)
	}
}

func TestSendWithoutTenantName(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	setName := ""
	input, _, _, _ := sendHelper(&origin, "alice@example.org", []string{"bob@example.org"}, []byte("TEST"), &setName, nil, nil, nil, nil)
	if input.TenantName != nil {
		t.Errorf("Unexpected TenantName: %s. Expected: nil", *input.TenantName)
	}
}

func TestSendWithTenantName(t *testing.T) {
	origin := net.TCPAddr{IP: []byte{127, 0, 0, 1}}
	tenantName := "tenant-a"
	c := Client{
		sesClient:  &mockSESClient{},
		tenantName: &tenantName,
		filter:     &relay.Filter{},
	}
	defer func() { testData.input = nil }()
	if err := c.Send(&origin, "alice@example.org", []string{"bob@example.org"}, []byte("TEST")); err != nil {
		t.Errorf("Unexpected error: %s", err)
	}
	if testData.input.TenantName == nil || *testData.input.TenantName != tenantName {
		t.Errorf("Unexpected TenantName: %v. Expected: %s", testData.input.TenantName, tenantName)
	}
}

func TestNew(t *testing.T) {
	setName := ""
	allowFromRegExp, _ := regexp.Compile(`^admin@example\.org$`)
	denyToRegExp, _ := regexp.Compile(`^bob@example\.org$`)
	sourceArn := "arn:aws:ses:us-east-1:123456789012:identity/example.com"
	fromArn := "arn:aws:ses:us-east-1:123456789012:identity/from.example.com"
	returnPathArn := "arn:aws:ses:us-east-1:123456789012:identity/return.example.com"
	arns := &relay.ARNs{
		SourceArn:     &sourceArn,
		FromArn:       &fromArn,
		ReturnPathArn: &returnPathArn,
	}
	filter := &relay.Filter{AllowFrom: allowFromRegExp, DenyTo: denyToRegExp}
	tenantName := "tenant-a"
	client := New(&setName, &tenantName, filter, arns)
	_, ok := interface{}(client).(relay.Client)
	if !ok {
		t.Error("Unexpected: client is not a relay.Client")
	}
	if client.setName != &setName {
		t.Errorf("Unexpected setName: %s", *client.setName)
	}
	if client.tenantName != &tenantName {
		t.Errorf("Unexpected tenantName: %s", *client.tenantName)
	}
	if client.filter != filter {
		t.Errorf("Unexpected filter: %v", client.filter)
	}
	if client.arns != arns {
		t.Errorf("Unexpected arns: %v", client.arns)
	}
	if client.arns.SourceArn != &sourceArn {
		t.Errorf("Unexpected sourceArn: %s", *client.arns.SourceArn)
	}
	if client.arns.FromArn != &fromArn {
		t.Errorf("Unexpected fromArn: %s", *client.arns.FromArn)
	}
	if client.arns.ReturnPathArn != &returnPathArn {
		t.Errorf("Unexpected returnPathArn: %s", *client.arns.ReturnPathArn)
	}
}
