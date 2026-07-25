package tcpapi

import (
	"testing"

	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/stretchr/testify/assert"
)

func TestTCPMessageAuthorization(t *testing.T) {
	assert.True(t, allowsTCPMessage(auth.RoleRead, MsgReadBatchReq))
	assert.True(t, allowsTCPMessage(auth.RoleRead, MsgListStudiesReq))
	assert.True(t, allowsTCPMessage(auth.RoleRead, MsgStatsReq))
	assert.True(t, allowsTCPMessage(auth.RoleRead, MsgQueryChannelReq))
	assert.False(t, allowsTCPMessage(auth.RoleRead, MsgWriteBatch))
	assert.False(t, allowsTCPMessage(auth.RoleRead, MsgCreateStudy))

	assert.True(t, allowsTCPMessage(auth.RoleWrite, MsgWriteBatch))
	assert.True(t, allowsTCPMessage(auth.RoleWrite, MsgReadBatchReq))
	assert.True(t, allowsTCPMessage(auth.RoleWrite, MsgDeleteStudyReq))
	assert.True(t, allowsTCPMessage(auth.RoleWrite, MsgUpdateStudyReq))
	assert.False(t, allowsTCPMessage(auth.RoleWrite, MsgAuthProof))

	assert.True(t, allowsTCPMessage(auth.RoleAdmin, MsgAuthProof))
}
