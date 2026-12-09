package quazal

import (
	"bytes"
	"errors"
	"github.com/princebyyourlogic/quetzal/internal/protocol/prudp"

	"github.com/princebyyourlogic/quetzal/internal/protocol/ddl"
	"github.com/princebyyourlogic/quetzal/internal/protocol/rmc"
)

const MaxAccountData = 16 * 1024

func cloneData(data *ddl.AnyData) *ddl.AnyData {
	if data == nil {
		return nil
	}
	return &ddl.AnyData{Type: data.Type, Payload: bytes.Clone(data.Payload)}
}

func validData(data *ddl.AnyData) bool {
	return data != nil && len(data.Type) > 0 && len(data.Type) <= 128 && !bytes.ContainsRune([]byte(data.Type), 0) && len(data.Payload) <= MaxAccountData
}

func (s *Service) setStatus(peer prudp.Peer, state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.registered {
		return nil, errors.New("status requires registered secure proof")
	}
	r := ddl.NewReader(args)
	status := r.String(128)
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	state.status = status
	if !state.guest && s.options.GameStatus != nil {
		s.options.GameStatus(peer, state.pid, status)
	}
	// The 0x8011 reply decoder reads no application fields.
	return nil, nil
}

func (s *Service) updateAccountData(state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.registered || state.guest {
		return nil, errors.New("profile update requires registered account proof")
	}
	if s.options.ValidateAccountData == nil {
		return nil, errors.New("account data schema is unavailable")
	}
	r := ddl.NewReader(args)
	public := ddl.AnyData{Type: r.String(128), Payload: r.Buffer(MaxAccountData)}
	private := ddl.AnyData{Type: r.String(128), Payload: r.Buffer(MaxAccountData)}
	if !r.Done() || !validData(&public) || !validData(&private) {
		return nil, ddl.ErrMalformed
	}
	if err := s.options.ValidateAccountData(public, private); err != nil {
		return nil, err
	}
	if err := s.options.Store.UpdateData(state.pid, public, private); err != nil {
		return nil, err
	}
	w := &ddl.Writer{}
	w.U32(rmc.Success)
	return w.Bytes()
}

// signupWithData is AccountManagement 25/21 (CreateAccountWithCustomData):
// the 25/1 fields followed by public and private any<Data> records, which the
// title schema must accept. The method returns void, so a success reply has
// no application fields. Titles without ValidateAccountData reject it.
func (s *Service) signupWithData(state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.guest || !state.registered {
		return nil, errors.New("signup requires a registered guest connection")
	}
	if s.options.ValidateAccountData == nil {
		return nil, errors.New("account data schema is unavailable")
	}
	r := ddl.NewReader(args)
	name, initial, contact, err := s.signupFields(r)
	if err != nil {
		return nil, err
	}
	public := ddl.AnyData{Type: r.String(128), Payload: r.Buffer(MaxAccountData)}
	private := ddl.AnyData{Type: r.String(128), Payload: r.Buffer(MaxAccountData)}
	if !r.Done() || !validData(&public) || !validData(&private) {
		return nil, ddl.ErrMalformed
	}
	if err := s.options.ValidateAccountData(public, private); err != nil {
		return nil, err
	}
	if _, err := s.options.Store.CreateWithData(name, initial, contact, public, private); err != nil {
		return nil, err
	}
	return nil, nil
}

func (s *Service) updateContact(state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.registered || state.guest {
		return nil, errors.New("contact update requires registered account proof")
	}
	r := ddl.NewReader(args)
	contact := r.String(255)
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	if err := s.options.Store.UpdateContact(state.pid, contact); err != nil {
		return nil, err
	}
	// AccountManagement reply 0x800c decodes one qResult, like 0x800d.
	w := &ddl.Writer{}
	w.U32(rmc.Success)
	return w.Bytes()
}
