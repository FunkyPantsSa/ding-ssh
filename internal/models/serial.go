package models

type SerialDeviceHint struct {
	VID          string `json:"vid,omitempty"`
	PID          string `json:"pid,omitempty"`
	SerialNumber string `json:"serialNumber,omitempty"`
}

type SerialPortInfo struct {
	PortName    string           `json:"portName"`
	DisplayName string           `json:"displayName"`
	IsUSB       bool             `json:"isUSB"`
	DeviceHint  SerialDeviceHint `json:"deviceHint"`
	BusyInApp   bool             `json:"busyInApp"`
	Key         string           `json:"-"`
}

type SerialOptions struct {
	PortName   string           `json:"portName"`
	BaudRate   int              `json:"baudRate"`
	DataBits   int              `json:"dataBits"`
	Parity     string           `json:"parity"`
	StopBits   int              `json:"stopBits"`
	EnterMode  string           `json:"enterMode"`
	DeviceHint SerialDeviceHint `json:"deviceHint"`
}

type SerialProfile struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Group        string        `json:"group"`
	Options      SerialOptions `json:"options"`
	CreatedAt    int64         `json:"createdAt"`
	UpdatedAt    int64         `json:"updatedAt"`
	LastOpenedAt int64         `json:"lastOpenedAt"`
}

type SerialOpenRequest struct {
	SessionID string        `json:"sessionId"`
	ProfileID string        `json:"profileId,omitempty"`
	Options   SerialOptions `json:"options"`
}

type SerialPage struct {
	PageID            string `json:"pageId"`
	Enabled           bool   `json:"enabled"`
	ProfilesAvailable bool   `json:"profilesAvailable"`
}

type SerialConnection struct {
	SessionID string        `json:"sessionId"`
	Options   SerialOptions `json:"options"`
	Warning   string        `json:"warning,omitempty"`
}

type SerialReadBatch struct {
	SessionID  string `json:"sessionId"`
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"nextOffset"`
	DataBase64 string `json:"dataBase64"`
	Status     string `json:"status"`
	ErrorCode  string `json:"errorCode,omitempty"`
}

type SerialError struct {
	Code           string `json:"code"`
	Field          string `json:"field,omitempty"`
	Retryable      bool   `json:"retryable"`
	Written        int    `json:"written,omitempty"`
	OwnerSessionID string `json:"ownerSessionId,omitempty"`
}

func (e *SerialError) Error() string { return e.Code }

type SerialResult[T any] struct {
	OK    bool         `json:"ok"`
	Value T            `json:"value"`
	Error *SerialError `json:"error,omitempty"`
}
