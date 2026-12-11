/*
Copyright (c) Facebook, Inc. and its affiliates.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package control

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// headSizeBytes is the wire size of NTPControlMsgHead, which the Data section follows.
const headSizeBytes = 12

// NTPClient is our client to talk to network. The main reason it exists is keeping track of Sequence number.
type NTPClient struct {
	Sequence   uint16
	Connection io.ReadWriter
}

// checkResponse reports whether head answers the request in packet. ntpd replies
// with the response bit set and with the opcode, sequence number and association
// ID of the request it is answering (RFC 1305 B.3), which is what ties a datagram
// to the request in flight: a stale response to an earlier request, or one sent by
// anything else that can reach this socket, otherwise reads as the answer to this
// one. ntpq discards a mismatch the same way (ntpq.c, getresponse).
func checkResponse(head, request *NTPControlMsgHead) error {
	switch {
	case head.GetMode() != Mode:
		return fmt.Errorf("got mode %d, want %d", head.GetMode(), Mode)
	case !head.IsResponse():
		return errors.New("got a request packet, want a response")
	case head.Sequence != request.Sequence:
		return fmt.Errorf("got response sequence %d, want %d", head.Sequence, request.Sequence)
	case head.GetOperation() != request.GetOperation():
		return fmt.Errorf("got response to operation %d, want %d", head.GetOperation(), request.GetOperation())
	case head.AssociationID != request.AssociationID:
		return fmt.Errorf("got response for association %d, want %d", head.AssociationID, request.AssociationID)
	}
	return nil
}

// CommunicateWithData sends package + data over connection, bumps Sequence num and parses (possibly multiple) response packets into NTPControlMsg packet.
// This function will always return single NTPControlMsg, even if under the hood it was split across multiple packets.
// Resulting NTPControlMsg will have Data section composed of combined Data sections from all packages.
func (n *NTPClient) CommunicateWithData(packet *NTPControlMsgHead, data []uint8) (*NTPControlMsg, error) {
	packet.Sequence = n.Sequence
	if len(data) > 0 {
		packet.Count = uint16(len(data))
	}
	n.Sequence++
	// create a buffer where we can compose full payload
	buf := new(bytes.Buffer)
	err := binary.Write(buf, binary.BigEndian, packet)
	if err != nil {
		return nil, err
	}
	err = binary.Write(buf, binary.BigEndian, data)
	if err != nil {
		return nil, err
	}
	// send full payload
	_, err = n.Connection.Write(buf.Bytes())
	if err != nil {
		return nil, err
	}
	var resultHead *NTPControlMsgHead
	resultData := make([]uint8, 0)
	// read packets till More flag is not set
	for {
		response := make([]uint8, 1024)
		head := new(NTPControlMsgHead)
		read, err := n.Connection.Read(response)
		if err != nil {
			return nil, err
		}
		if read < headSizeBytes {
			return nil, fmt.Errorf("truncated response: got %d bytes, want at least %d", read, headSizeBytes)
		}
		r := bytes.NewReader(response[:headSizeBytes])
		if err = binary.Read(r, binary.BigEndian, head); err != nil {
			return nil, err
		}
		if err := checkResponse(head, packet); err != nil {
			return nil, err
		}
		if int(head.Count) > read-headSizeBytes {
			return nil, fmt.Errorf("response declares %d data octets, but only %d were received", head.Count, read-headSizeBytes)
		}
		resultData = append(resultData, response[headSizeBytes:headSizeBytes+int(head.Count)]...)
		if !head.HasMore() {
			resultHead = head
			break
		}
	}
	return &NTPControlMsg{NTPControlMsgHead: *resultHead, Data: resultData}, nil
}

// Communicate sends package over connection, bumps Sequence num and parses (possibly multiple) response packets into NTPControlMsg packet.
// This function will always return single NTPControlMsg, even if under the hood it was split across multiple packets.
// Resulting NTPControlMsg will have Data section composed of combined Data sections from all packages.
func (n *NTPClient) Communicate(packet *NTPControlMsgHead) (*NTPControlMsg, error) {
	return n.CommunicateWithData(packet, nil)
}
