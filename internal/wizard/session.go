// Copyright (C) 2026 K5LEB
// SPDX-License-Identifier: GPL-3.0-or-later

package wizard

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/bbeamer41/crossbeam/internal/graywolf"
	"github.com/bbeamer41/crossbeam/internal/radio"
	"github.com/bbeamer41/crossbeam/internal/settings"
)

// Form is what the operator typed on the current step. Empty fields are
// left empty on purpose. There is no default frequency.
type Form struct {
	Frequency string
	Password  string
	Repeat    string
	Model     string
	Sound     string
	Kiss      string
}

// Hooks are the only side effects. Confirm calls them after the step is
// accepted. Classify and View do not.
type Hooks struct {
	Start     func(context.Context) error
	Open      func(context.Context, string) (*graywolf.Client, error)
	Save      func(context.Context, map[string]string) (map[string]string, error)
	Sync      func(context.Context, map[string]string) error
	Dial      func(context.Context, string) error
	Models    func(context.Context) ([]radio.Model, error)
	Listening func(string) bool
}

// View is the page for the current step. Result is the step that was
// just confirmed. Proposal is the step that is not applied yet.
type View struct {
	Found     string
	Path      string
	Choices   []string
	StepID    string
	Title     string
	Proposal  string
	Result    string
	Error     string
	NeedFreq  bool
	NeedPass  bool
	NeedModel bool
	NeedSound bool
	NeedKiss  bool
	Sounds    []Sound
	Done      bool
	Detected  bool
	// Confirmed is true only for a step the operator just accepted.
	// Cancel, back, and detect leave it false.
	Confirmed bool
}

// Session is one wizard. The password stays here and is not a setting.
type Session struct {
	Report    Report
	Path      string
	Index     int
	Client    *graywolf.Client
	Sound     Sound
	PTT       PTT
	InputID   uint32
	OutputID  uint32
	ChannelID uint32
	CatDevice string
	CatRig    string
	CatName   string
	Result    string
	Done      bool

	// Done steps that talk to Graywolf. A step confirmed again after
	// Back, after choosing another path, or in a later Detect is not
	// sent to Graywolf a second time, so no second copy is added.
	// Those flags live in this process. After a restart, apply asks
	// Graywolf what it already has and skips a second copy there too.
	passwordDone bool
	audioDone    bool
	channelDone  bool
	pttDone      bool
	kissDone     bool
	audioMsg     string
	channelMsg   string
	pttMsg       string
	kissMsg      string
	audioSound   string
	inputAdded   bool
	outputAdded  bool
	inputDev     graywolf.AudioDevice
	outputDev    graywolf.AudioDevice
	channelRow   graywolf.Channel
}

// NewSession starts from a classification. Nothing is written.
func NewSession(rep Report) *Session {
	return &Session{Report: rep, Path: rep.Path}
}

// ResumeFrom carries the Graywolf steps already done in an earlier
// session, and its signed-in Graywolf client, into this one. Detect
// starts a new session, and this keeps a second run from adding the
// sound devices, the channel, PTT, or the KISS listen again.
func (s *Session) ResumeFrom(prev *Session) {
	if s == nil || prev == nil {
		return
	}
	s.passwordDone = prev.passwordDone
	s.audioDone, s.audioMsg, s.audioSound = prev.audioDone, prev.audioMsg, prev.audioSound
	s.channelDone, s.channelMsg = prev.channelDone, prev.channelMsg
	s.pttDone, s.pttMsg = prev.pttDone, prev.pttMsg
	s.kissDone, s.kissMsg = prev.kissDone, prev.kissMsg
	s.InputID, s.OutputID, s.ChannelID = prev.InputID, prev.OutputID, prev.ChannelID
	s.inputAdded, s.outputAdded = prev.inputAdded, prev.outputAdded
	s.inputDev, s.outputDev = prev.inputDev, prev.outputDev
	s.channelRow = prev.channelRow
	s.Sound, s.PTT = prev.Sound, prev.PTT
	if s.Client == nil {
		s.Client = prev.Client
	}
}

// Choose selects a path. It does not undo a step already confirmed and
// it writes nothing.
func (s *Session) Choose(path string) error {
	switch path {
	case PathUSB, PathInterface, PathTNC:
	default:
		return fmt.Errorf("Choose a USB radio, an external sound interface, or a hardware KISS TNC. Nothing was changed.")
	}
	s.Path = path
	s.Index = 0
	s.Done = false
	s.Result = "You chose the " + PathLabel(path) + ". Nothing was changed until you confirm."
	return nil
}

// Back moves to the previous step and writes nothing.
func (s *Session) Back() {
	if s.Index > 0 {
		s.Index--
	}
	s.Done = false
	s.Result = "Went back. Nothing was changed."
}

// View renders the current proposal. It has no side effects.
func (s *Session) View() View {
	if s == nil {
		return View{}
	}
	v := View{
		Found: s.Report.Found, Path: s.Path, Choices: []string{PathUSB, PathInterface, PathTNC},
		Result: s.Result, Detected: true, Done: s.Done,
	}
	if s.Report.None && s.Path == "" {
		v.Error = s.Report.Found
		v.Found = ""
	}
	steps := s.steps()
	if s.Done || s.Index >= len(steps) {
		v.Done = true
		v.Proposal = ""
		return v
	}
	if s.Path == "" {
		v.Title = "Choose a path"
		v.Proposal = "Choose one path. Nothing will change until you confirm a step."
		return v
	}
	id := steps[s.Index]
	v.StepID = id
	v.Title = stepTitle(id)
	v.Proposal = s.proposal(id)
	v.NeedFreq = id == StepRadio || id == StepCAT
	v.NeedPass = id == StepPassword
	v.NeedModel = id == StepRadio || id == StepCAT
	v.NeedSound = id == StepAudio && s.Path == PathInterface && len(s.Report.Iface.Sounds) > 1
	v.NeedKiss = id == StepTNC
	if v.NeedSound {
		v.Sounds = s.Report.Iface.Sounds
	}
	return v
}

// Confirm applies the current step and advances. A rejected step stays put.
func (s *Session) Confirm(ctx context.Context, form Form, hooks Hooks) (View, error) {
	if s.Path == "" {
		return s.fail("Choose a path first. Nothing was changed.")
	}
	steps := s.steps()
	if s.Index >= len(steps) {
		s.Done = true
		return s.fail("The wizard is already finished. Nothing was changed.")
	}
	id := steps[s.Index]
	msg, err := s.apply(ctx, id, form, hooks)
	if err != nil {
		return s.fail(err.Error())
	}
	s.Result = msg
	s.Index++
	if s.Index >= len(steps) {
		s.Done = true
	}
	v := s.View()
	v.Confirmed = true
	return v, nil
}

func (s *Session) fail(msg string) (View, error) {
	s.Result = ""
	v := s.View()
	v.Error = msg
	v.Result = ""
	return v, fmt.Errorf("%s", msg)
}

func (s *Session) steps() []string {
	return Steps(s.Path, s.Path == PathInterface && s.Report.CAT.OK)
}

func (s *Session) apply(ctx context.Context, id string, form Form, hooks Hooks) (string, error) {
	switch id {
	case StepAlready:
		if s.Report.Iface.Note != "" {
			return s.Report.Iface.Note, nil
		}
		return "The radio dial will not be changed. The radio should already be on your local packet frequency. Hamlib will not be run.", nil
	case StepRadio:
		return s.applyRadio(ctx, form, hooks, true)
	case StepCAT:
		return s.applyRadio(ctx, form, hooks, false)
	case StepPassword:
		return s.applyPassword(ctx, form, hooks)
	case StepAudio:
		return s.applyAudio(ctx, form, hooks)
	case StepChannel:
		return s.applyChannel(ctx, hooks)
	case StepPTT:
		return s.applyPTT(ctx, hooks)
	case StepKissGW:
		return s.applyKissGW(ctx, hooks)
	case StepModem:
		return s.applyModem(ctx, hooks, "127.0.0.1:8001")
	case StepTNC:
		return s.applyTNC(ctx, form, hooks)
	default:
		return "", fmt.Errorf("That step is not part of this path. Nothing was changed.")
	}
}

func (s *Session) applyRadio(ctx context.Context, form Form, hooks Hooks, required bool) (string, error) {
	freq := strings.TrimSpace(form.Frequency)
	if freq == "" {
		if required {
			return "The frequency is empty, so the dial was left alone. Hamlib was not run.", nil
		}
		return "The frequency is empty, so this optional step was skipped. Hamlib was not run.", nil
	}
	name, device, rig := s.radioTarget()
	if device == "" {
		return "", fmt.Errorf("No CAT port with a /dev/serial/by-id name was found. Plug the radio in and choose Detect, or leave the frequency empty. Nothing was changed.")
	}
	model := strings.TrimSpace(form.Model)
	if model == "" {
		models, err := loadModels(ctx, hooks)
		if err != nil {
			return "", fmt.Errorf("The hamlib model list could not be read. Type the model number. Nothing was changed.")
		}
		if found, ok := radio.FindModel(models, rig); ok {
			model = found.ID
			if found.Label != "" {
				name = found.Label
			}
		}
	}
	if model == "" {
		return "", fmt.Errorf("Type the hamlib model number for %s. Hamlib will not run until you do. Nothing was changed.", name)
	}
	if _, err := strconv.Atoi(model); err != nil {
		return "", fmt.Errorf("The hamlib model number has to be digits. Nothing was changed.")
	}
	patch := map[string]string{
		settings.KeyRadioModel:     model,
		settings.KeyRadioDevice:    device,
		settings.KeyRadioFrequency: freq,
		settings.KeyRadioMode:      "FM",
	}
	saved, err := hooks.Save(ctx, patch)
	if err != nil {
		return "", fmt.Errorf("%s Nothing was changed.", err.Error())
	}
	if hooks.Sync != nil {
		if err := hooks.Sync(ctx, saved); err != nil {
			return "", fmt.Errorf("Hamlib did not set the dial: %s. CAT PTT stayed off. Fix the radio and confirm this step again.", err.Error())
		}
	}
	s.CatDevice = device
	s.CatRig = rig
	s.CatName = name
	return fmt.Sprintf("Hamlib set %s on %s to FM at %s MHz. Hamlib does not modulate and does not key. CAT PTT stays off.", name, device, saved[settings.KeyRadioFrequency]), nil
}

func (s *Session) radioTarget() (name, device, rig string) {
	if s.Path == PathUSB && s.Report.USB.OK {
		return s.Report.USB.Name, s.Report.USB.Device, s.Report.USB.Rig
	}
	if s.Report.CAT.OK {
		return s.Report.CAT.Name, s.Report.CAT.Device, s.Report.CAT.Rig
	}
	return "", "", ""
}

func (s *Session) applyPassword(ctx context.Context, form Form, hooks Hooks) (string, error) {
	if s.passwordDone && s.Client != nil && form.Password == "" && form.Repeat == "" {
		return "The Graywolf password was already set in this panel session. Leave both boxes empty to keep it, or type a new password in both boxes to change it.", nil
	}
	if err := passwordOK(form.Password, form.Repeat); err != nil {
		return "", err
	}
	if err := s.needSound(); err != nil {
		return "", err
	}
	if hooks.Start == nil || hooks.Open == nil {
		return "", fmt.Errorf("Graywolf cannot be started from this panel. Nothing was changed.")
	}
	if err := hooks.Start(ctx); err != nil {
		return "", fmt.Errorf("Graywolf did not start. %s Confirm this step again. Nothing else was changed.", err.Error())
	}
	client, err := hooks.Open(ctx, form.Password)
	if err != nil {
		return "", fmt.Errorf("%s Confirm this step again. The Graywolf database was not edited by hand.", err.Error())
	}
	s.Client = client
	s.passwordDone = true
	return "Graywolf is running and the password is set. You do not open port 8080.", nil
}

func (s *Session) needSound() error {
	if s.Path == PathTNC {
		return nil
	}
	if s.Path == PathUSB && s.Report.USB.OK && s.Report.USB.Sound.Path != "" {
		return nil
	}
	if s.Path == PathInterface && len(s.Report.Iface.Sounds) > 0 {
		return nil
	}
	return fmt.Errorf("No sound device was found. Plug in the interface and choose Detect. Nothing was changed.")
}

func (s *Session) applyAudio(ctx context.Context, form Form, hooks Hooks) (string, error) {
	if err := s.needClient(); err != nil {
		return "", err
	}
	if s.audioDone && !soundChanged(form.Sound, s.audioSound, s.Sound.Label) {
		return "The sound device was already added to Graywolf. " + s.audioMsg + " It was not added again.", nil
	}
	sound, err := s.pickSound(form.Sound)
	if err != nil {
		return "", err
	}
	if (s.inputAdded || s.outputAdded) && sound.Path != s.audioSound && !s.audioDone {
		return "", fmt.Errorf("Graywolf already has part of %s from an earlier try. Choose that sound device again. Nothing was changed.", s.audioSound)
	}
	ptt := PlanPTT(sound, s.catPort(), nil)
	if ptt.Method == "" || (ptt.Device != "" && ptt.Device == s.catPort()) {
		return "", fmt.Errorf("Graywolf and hamlib would use the same serial device. Nothing was changed.")
	}
	if err := s.adoptAudio(ctx, sound, ptt); err != nil {
		return "", stopGraywolf(err)
	}
	if s.audioDone {
		return "The sound device was already added to Graywolf. " + s.audioMsg + " It was not added again.", nil
	}
	changed := false
	if !s.inputAdded {
		inID, err := s.Client.AddAudio(ctx, graywolf.AudioRequest{
			Name: audioInputName, Direction: "input", SourceType: "soundcard",
			DevicePath: sound.Path, SampleRate: 48000, Channels: 1, Format: "s16",
		})
		if err != nil {
			return "", stopGraywolf(err)
		}
		s.InputID = inID
		s.inputAdded = true
		s.audioSound = sound.Path
		s.inputDev = graywolf.AudioDevice{
			ID: inID, Name: audioInputName, Direction: "input", SourceType: "soundcard",
			DevicePath: sound.Path, SampleRate: 48000, Channels: 1, Format: "s16",
		}
	} else if s.inputDev.DevicePath != sound.Path {
		if err := s.Client.UpdateAudio(ctx, s.InputID, audioUpdate(s.inputDev, sound.Path)); err != nil {
			return "", stopGraywolf(err)
		}
		changed = true
		s.inputDev.DevicePath = sound.Path
	}
	if !s.outputAdded {
		outID, err := s.Client.AddAudio(ctx, graywolf.AudioRequest{
			Name: audioOutputName, Direction: "output", SourceType: "soundcard",
			DevicePath: sound.Path, SampleRate: 48000, Channels: 1, Format: "s16",
		})
		if err != nil {
			return "", stopGraywolf(err)
		}
		s.OutputID = outID
		s.outputAdded = true
		s.outputDev = graywolf.AudioDevice{
			ID: outID, Name: audioOutputName, Direction: "output", SourceType: "soundcard",
			DevicePath: sound.Path, SampleRate: 48000, Channels: 1, Format: "s16",
		}
	} else if s.outputDev.DevicePath != sound.Path {
		if err := s.Client.UpdateAudio(ctx, s.OutputID, audioUpdate(s.outputDev, sound.Path)); err != nil {
			return "", stopGraywolf(err)
		}
		changed = true
		s.outputDev.DevicePath = sound.Path
	}
	moved := s.audioDone && s.audioSound != sound.Path
	s.Sound = sound
	s.PTT = ptt
	s.audioSound = sound.Path
	s.audioDone = true
	s.audioMsg = "Graywolf will use " + soundLabel(sound) + " for audio input and output. " + ptt.Note
	if moved || changed {
		// The channel, PTT, and KISS listen are checked again against
		// Graywolf on their own steps, so a new sound device is followed.
		s.channelDone, s.pttDone, s.kissDone = false, false, false
		return "Graywolf now uses " + soundLabel(sound) + " for the sound devices it already had. " + s.audioMsg + " No second copy was added.", nil
	}
	return s.audioMsg, nil
}

// soundChanged reports whether the operator picked a sound device other
// than the one already confirmed. An empty choice keeps that device.
func soundChanged(want, path, label string) bool {
	want = strings.TrimSpace(want)
	return want != "" && want != path && want != label
}

const (
	audioInputName  = "Packet input"
	audioOutputName = "Packet output"
	channelName     = "Packet"
)

// audioUpdate is the listed row with only its device path changed.
func audioUpdate(dev graywolf.AudioDevice, path string) graywolf.AudioRequest {
	return graywolf.AudioRequest{
		Name: dev.Name, Direction: dev.Direction, SourceType: dev.SourceType, DevicePath: path,
		SampleRate: dev.SampleRate, Channels: dev.Channels, Format: dev.Format, GainDB: dev.GainDB,
	}
}

func (s *Session) applyChannel(ctx context.Context, hooks Hooks) (string, error) {
	if err := s.needClient(); err != nil {
		return "", err
	}
	if s.InputID == 0 || s.OutputID == 0 {
		return "", fmt.Errorf("Confirm the audio step first. Nothing was changed.")
	}
	if s.channelDone {
		return "The channel was already added to Graywolf. " + s.channelMsg + " It was not added again.", nil
	}
	found, err := s.adoptChannel(ctx)
	if err != nil {
		return "", stopGraywolf(err)
	}
	if found {
		row := s.channelRow
		if row.InputDeviceID == nil || *row.InputDeviceID != s.InputID || row.OutputDeviceID != s.OutputID {
			if err := s.Client.BindChannel(ctx, row, s.InputID, s.OutputID); err != nil {
				return "", stopGraywolf(err)
			}
			in := s.InputID
			s.channelRow.InputDeviceID, s.channelRow.OutputDeviceID = &in, s.OutputID
			return "The channel Graywolf already had now uses the sound devices from the sound step. " + s.channelMsg + " It was not added again.", nil
		}
		return "The channel was already added to Graywolf. " + s.channelMsg + " It was not added again.", nil
	}
	enabled := true
	in := s.InputID
	id, err := s.Client.AddChannel(ctx, graywolf.ChannelRequest{
		Name: "Packet", Mode: "packet", InputDeviceID: &in, OutputDeviceID: s.OutputID,
		ModemType: "afsk", BitRate: 1200, MarkFreq: 1200, SpaceFreq: 2200, Enabled: &enabled,
	})
	if err != nil {
		return "", stopGraywolf(err)
	}
	s.ChannelID = id
	s.channelDone = true
	s.channelMsg = "Graywolf has an AFSK channel at 1200 baud, mark 1200 Hz, space 2200 Hz. 9600 baud is not used."
	return s.channelMsg, nil
}

func (s *Session) applyPTT(ctx context.Context, hooks Hooks) (string, error) {
	if err := s.needClient(); err != nil {
		return "", err
	}
	if s.ChannelID == 0 {
		return "", fmt.Errorf("Confirm the channel step first. Nothing was changed.")
	}
	if s.pttDone {
		return "PTT was already saved in Graywolf. " + s.pttMsg + " It was not saved again.", nil
	}
	if s.PTT.Method == "" {
		s.PTT = PlanPTT(s.Sound, s.catPort(), nil)
	}
	if s.PTT.Method == "" || (s.PTT.Device != "" && s.PTT.Device == s.catPort()) {
		return "", fmt.Errorf("Graywolf and hamlib would use the same serial device. Nothing was changed.")
	}
	row, found, err := s.adoptPTT(ctx)
	if err != nil {
		return "", stopGraywolf(err)
	}
	if found {
		if row.Method != s.PTT.Method || (s.PTT.Device != "" && row.DevicePath != s.PTT.Device) || row.GPIOPin != s.PTT.GPIO {
			err := s.Client.UpdatePTT(ctx, row, graywolf.PTTRequest{
				ChannelID: s.ChannelID, Method: s.PTT.Method, DevicePath: s.PTT.Device, GPIOPin: s.PTT.GPIO,
			})
			if err != nil {
				return "", stopGraywolf(err)
			}
			return "PTT in Graywolf now matches the sound device from the sound step. " + s.pttMsg + " It was not saved again.", nil
		}
		return "PTT was already saved in Graywolf. " + s.pttMsg + " It was not saved again.", nil
	}
	err = s.Client.SetPTT(ctx, graywolf.PTTRequest{
		ChannelID: s.ChannelID, Method: s.PTT.Method, DevicePath: s.PTT.Device, GPIOPin: s.PTT.GPIO,
	})
	if err != nil {
		return "", stopGraywolf(err)
	}
	s.pttDone = true
	s.pttMsg = "Graywolf PTT is " + s.PTT.Method + ". " + s.PTT.Note + " The radio was not keyed."
	return s.pttMsg, nil
}

func (s *Session) applyKissGW(ctx context.Context, hooks Hooks) (string, error) {
	if err := s.needClient(); err != nil {
		return "", err
	}
	if s.kissDone {
		return "The KISS listen was already saved in Graywolf. " + s.kissMsg + " It was not saved again.", nil
	}
	row, found, err := s.adoptKISS(ctx)
	if err != nil {
		return "", stopGraywolf(err)
	}
	if found && s.ChannelID != 0 && row.Channel != s.ChannelID {
		if err := s.Client.PointKISS(ctx, row, s.ChannelID); err != nil {
			return "", stopGraywolf(err)
		}
	}
	if !found {
		enabled := true
		err = s.Client.SetKISS(ctx, graywolf.KISSRequest{
			Type: "tcp", TCPPort: 8001, LocalOnly: true, Mode: "modem", Channel: s.ChannelID,
			AllowConnectedMode: true, GateTxToIs: false, Enabled: &enabled,
		})
		if err != nil {
			return "", stopGraywolf(err)
		}
	}
	if err := s.Client.SetDigipeater(ctx, false); err != nil {
		return "", stopGraywolf(err)
	}
	if err := s.Client.SetIGate(ctx, false); err != nil {
		return "", stopGraywolf(err)
	}
	s.kissDone = true
	s.kissMsg = "Graywolf listens for KISS on 127.0.0.1:8001 in modem mode with connected mode on. gate_tx_to_is is off. The digipeater is off. The iGate is off."
	if found {
		return "The KISS listen was already saved in Graywolf. " + s.kissMsg + " It was not saved again.", nil
	}
	return s.kissMsg, nil
}

// adoptAudio finds the sound devices the wizard already put in Graywolf.
// It looks for the names the wizard gives them, "Packet input" and
// "Packet output", so a device is found again even when its path
// changed, for example when the operator picks another sound device on
// a later run. A row with the same path and direction also counts, for
// a device that was renamed. The lowest id wins when Graywolf already
// has duplicates. A restart has no in-memory flags, and posting the
// same device again would add a second copy.
func (s *Session) adoptAudio(ctx context.Context, sound Sound, ptt PTT) error {
	list, err := s.Client.ListAudio(ctx)
	if err != nil {
		return err
	}
	pick := func(name, direction string) (graywolf.AudioDevice, bool) {
		var best graywolf.AudioDevice
		found := false
		for _, dev := range list {
			if dev.ID == 0 || dev.Direction != direction || dev.Name != name {
				continue
			}
			if !found || dev.ID < best.ID {
				best, found = dev, true
			}
		}
		if found {
			return best, true
		}
		for _, dev := range list {
			if dev.ID == 0 || dev.Direction != direction || dev.DevicePath != sound.Path {
				continue
			}
			if !found || dev.ID < best.ID {
				best, found = dev, true
			}
		}
		return best, found
	}
	if dev, ok := pick(audioInputName, "input"); ok {
		s.InputID, s.inputAdded, s.inputDev = dev.ID, true, dev
	}
	if dev, ok := pick(audioOutputName, "output"); ok {
		s.OutputID, s.outputAdded, s.outputDev = dev.ID, true, dev
	}
	if s.audioSound == "" && !s.audioDone {
		if s.inputAdded {
			s.audioSound = s.inputDev.DevicePath
		} else if s.outputAdded {
			s.audioSound = s.outputDev.DevicePath
		}
	}
	if s.inputAdded && s.outputAdded && s.inputDev.DevicePath == sound.Path && s.outputDev.DevicePath == sound.Path {
		s.Sound = sound
		s.PTT = ptt
		s.audioSound = sound.Path
		s.audioDone = true
		s.audioMsg = "Graywolf will use " + soundLabel(sound) + " for audio input and output. " + ptt.Note
	}
	return nil
}

// adoptChannel keeps the 1200 baud channel already bound to the sound
// devices from adoptAudio.
func (s *Session) adoptChannel(ctx context.Context) (bool, error) {
	list, err := s.Client.ListChannels(ctx)
	if err != nil {
		return false, err
	}
	// The channel named "Packet" is the one the wizard adds. It counts
	// even when it is bound to other sound devices; applyChannel then
	// points it at the devices from the sound step.
	var best graywolf.Channel
	for _, ch := range list {
		if ch.ID == 0 || ch.Name != channelName {
			continue
		}
		if best.ID == 0 || ch.ID < best.ID {
			best = ch
		}
	}
	if best.ID == 0 {
		for _, ch := range list {
			if ch.ID == 0 || ch.InputDeviceID == nil || *ch.InputDeviceID != s.InputID || ch.OutputDeviceID != s.OutputID {
				continue
			}
			if ch.BitRate != 0 && ch.BitRate != 1200 {
				continue
			}
			best = ch
			break
		}
	}
	if best.ID == 0 {
		return false, nil
	}
	s.ChannelID = best.ID
	s.channelRow = best
	s.channelDone = true
	s.channelMsg = "Graywolf has an AFSK channel at 1200 baud, mark 1200 Hz, space 2200 Hz. 9600 baud is not used."
	return true, nil
}

// adoptPTT keeps the PTT row already saved for this channel.
func (s *Session) adoptPTT(ctx context.Context) (graywolf.PTTConfig, bool, error) {
	list, err := s.Client.ListPTT(ctx)
	if err != nil {
		return graywolf.PTTConfig{}, false, err
	}
	for _, row := range list {
		if row.ChannelID != s.ChannelID || s.ChannelID == 0 {
			continue
		}
		s.pttDone = true
		s.pttMsg = "Graywolf PTT is " + s.PTT.Method + ". " + s.PTT.Note + " The radio was not keyed."
		return row, true, nil
	}
	return graywolf.PTTConfig{}, false, nil
}

// adoptKISS reports whether Graywolf already listens for TCP KISS on
// port 8001. Posting that listener again makes Graywolf return 500.
func (s *Session) adoptKISS(ctx context.Context) (graywolf.KISSConfig, bool, error) {
	list, err := s.Client.ListKISS(ctx)
	if err != nil {
		return graywolf.KISSConfig{}, false, err
	}
	for _, row := range list {
		if row.Type == "tcp" && row.TCPPort == 8001 {
			return row, true, nil
		}
	}
	return graywolf.KISSConfig{}, false, nil
}

func (s *Session) applyModem(ctx context.Context, hooks Hooks, addr string) (string, error) {
	return s.saveKiss(ctx, hooks, addr, "Crossbeam will dial the Graywolf KISS port.")
}

func (s *Session) applyTNC(ctx context.Context, form Form, hooks Hooks) (string, error) {
	addr := strings.TrimSpace(form.Kiss)
	if addr == "" && s.Report.TNC.OK {
		addr = s.Report.TNC.Address
	}
	if addr == "" {
		return "", fmt.Errorf("Type the KISS address. Use host:port, or a serial device under /dev/ttyUSB, /dev/ttyACM, /dev/rfcomm, or /dev/serial/by-id. Nothing was changed.")
	}
	msg, err := s.saveKiss(ctx, hooks, addr, "Graywolf was not configured. PTT stays inside the TNC.")
	if err != nil {
		return "", err
	}
	if s.Report.TNC.Note != "" && strings.TrimSpace(form.Kiss) == "" {
		msg = s.Report.TNC.Note + " " + msg
	}
	return msg, nil
}

func (s *Session) saveKiss(ctx context.Context, hooks Hooks, addr, extra string) (string, error) {
	if hooks.Save == nil {
		return "", fmt.Errorf("The modem address could not be saved. Nothing was changed.")
	}
	saved, err := hooks.Save(ctx, map[string]string{settings.KeyKiss: addr})
	if err != nil {
		return "", fmt.Errorf("%s Nothing was changed.", err.Error())
	}
	got := saved[settings.KeyKiss]
	if hooks.Dial != nil {
		if err := hooks.Dial(ctx, got); err != nil {
			return "", fmt.Errorf("The modem address is saved as %s, but Crossbeam is not dialing it yet: %s. Confirm this step again.", got, err.Error())
		}
	}
	listen := "Nothing is listening on " + got + "."
	if strings.HasPrefix(got, "/") {
		listen = "Crossbeam is dialing the serial KISS device " + got + "."
	} else if hooks.Listening != nil && hooks.Listening(got) {
		listen = "Something is listening on " + got + "."
	}
	return "Saved modem address " + got + ". " + extra + " " + listen, nil
}

func (s *Session) pickSound(want string) (Sound, error) {
	if s.Path == PathUSB {
		if !s.Report.USB.OK || s.Report.USB.Sound.Path == "" {
			return Sound{}, fmt.Errorf("No built-in sound device was found for this radio. Plug it in and choose Detect. Nothing was changed.")
		}
		return s.Report.USB.Sound, nil
	}
	sounds := s.Report.Iface.Sounds
	if len(sounds) == 0 {
		return Sound{}, fmt.Errorf("No sound device was found. Plug in the interface and choose Detect. Nothing was changed.")
	}
	want = strings.TrimSpace(want)
	if want == "" {
		return sounds[0], nil
	}
	for _, sound := range sounds {
		if sound.Path == want || sound.Label == want {
			return sound, nil
		}
	}
	return Sound{}, fmt.Errorf("That sound device was not found. Choose Detect again. Nothing was changed.")
}

func (s *Session) catPort() string {
	if s.CatDevice != "" {
		return s.CatDevice
	}
	if s.Path == PathUSB {
		return s.Report.USB.Device
	}
	return s.Report.CAT.Device
}

func (s *Session) needClient() error {
	if s.Client == nil {
		return fmt.Errorf("Set the Graywolf password first. Nothing was changed.")
	}
	return nil
}

func (s *Session) proposal(id string) string {
	switch id {
	case StepAlready:
		if s.Report.Iface.Note != "" {
			return s.Report.Iface.Note
		}
		return "The radio dial will not be changed. The radio should already be on your local packet frequency. Hamlib will not be run."
	case StepRadio:
		name, device, _ := s.radioTarget()
		if name == "" {
			name = "the USB radio"
		}
		if device == "" {
			device = "its /dev/serial/by-id port"
		}
		return "Hamlib will set " + name + " on " + device + " to FM at the packet frequency you type. Empty frequency leaves the dial alone. Hamlib does not modulate and does not key. CAT PTT stays off."
	case StepCAT:
		name := s.Report.CAT.Name
		if name == "" {
			name = "the CAT port"
		}
		return "Optional: Hamlib can set " + name + " to FM at the packet frequency you type. Leave the frequency empty to skip this step. The dial is not changed until you confirm a frequency. CAT PTT stays off."
	case StepPassword:
		return "Graywolf will be started if it is stopped, and its password will be set. You do not open port 8080. The password is not saved in Crossbeam's settings."
	case StepAudio:
		return "Graywolf will use the radio sound device for input and output. 1200 baud AFSK is the next step. 9600 baud is not used."
	case StepChannel:
		return "Graywolf will get a packet channel: modem type AFSK, 1200 baud, mark 1200 Hz, space 2200 Hz. 9600 baud is not used."
	case StepPTT:
		note := s.PTT.Note
		if note == "" {
			note = "A supported PTT method will be saved so an unconfigured PTT line does not drop outgoing frames. The radio is not keyed by this step. CAT PTT stays off."
		}
		return note
	case StepKissGW:
		return "Graywolf will listen for KISS TCP on 127.0.0.1:8001, modem mode, connected mode on, gate_tx_to_is off. The digipeater will be turned off. The iGate will be turned off."
	case StepModem:
		return "Crossbeam will save modem address 127.0.0.1:8001 and dial it. The panel will say whether anything is listening. Crossbeam does not open that port itself."
	case StepTNC:
		addr := "the address you type"
		if s.Report.TNC.OK && s.Report.TNC.Address != "" {
			addr = s.Report.TNC.Address
		}
		note := "Crossbeam will connect to " + addr + ". Graywolf will not be configured. PTT stays inside the TNC."
		if s.Report.TNC.Note != "" {
			note = s.Report.TNC.Note + " " + note
		}
		return note
	default:
		return ""
	}
}

func stepTitle(id string) string {
	switch id {
	case StepAlready:
		return "Leave the dial alone"
	case StepRadio, StepCAT:
		return "Set the dial"
	case StepPassword:
		return "Graywolf password"
	case StepAudio:
		return "Sound device"
	case StepChannel:
		return "1200 baud AFSK"
	case StepPTT:
		return "PTT"
	case StepKissGW:
		return "KISS listen"
	case StepModem, StepTNC:
		return "Connect Crossbeam"
	default:
		return "Radio"
	}
}

func passwordOK(password, repeat string) error {
	if password != repeat {
		return fmt.Errorf("Type the same Graywolf password in both boxes. Nothing was changed.")
	}
	if password == "" || len(password) < 8 || len(password) > 72 {
		return fmt.Errorf("Use at least 8 characters and at most 72 bytes for the Graywolf password. Nothing was changed.")
	}
	for i := 0; i < len(password); i++ {
		if password[i] < 0x20 || password[i] == 0x7f {
			return fmt.Errorf("The Graywolf password cannot contain a control character. Nothing was changed.")
		}
	}
	return nil
}

func loadModels(ctx context.Context, hooks Hooks) ([]radio.Model, error) {
	if hooks.Models == nil {
		return nil, nil
	}
	return hooks.Models(ctx)
}

func stopGraywolf(err error) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	if strings.Contains(text, "Graywolf has no ") {
		return fmt.Errorf("Stop on this step. %s The database was not edited by hand.", text)
	}
	return fmt.Errorf("%s Confirm this step again. The database was not edited by hand.", text)
}
