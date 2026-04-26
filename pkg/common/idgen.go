package common

import (
	"fmt"
	"sync"

	"github.com/bwmarrin/snowflake"
)

var (
	idGen     *snowflake.Node
	idGenOnce sync.Once
	idGenErr  error
)

// InitIDGenerator initializes the snowflake ID generator.
// nodeID should be unique per server instance (0-1023).
func InitIDGenerator(nodeID int64) error {
	idGenOnce.Do(func() {
		idGen, idGenErr = snowflake.NewNode(nodeID)
	})
	return idGenErr
}

// GenerateStudyID generates a unique study ID using snowflake algorithm.
// Returns a string like "1792181234567892992"
func GenerateStudyID() (string, error) {
	if idGen == nil {
		// Auto-initialize with node 1 if not explicitly initialized
		if err := InitIDGenerator(1); err != nil {
			return "", fmt.Errorf("init id generator: %w", err)
		}
	}
	return idGen.Generate().String(), nil
}
