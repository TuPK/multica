package managedagent

import "strings"

// IsOperator reports whether the request user is the managed-agent operator.
// The operator is the account named by MANAGED_AGENT_OPERATOR_USER_ID. An unset
// operator matches nobody, so a deployment without the variable never grants
// the operator view.
func IsOperator(viewerUserID, operatorUserID string) bool {
	return operatorUserID != "" && strings.EqualFold(viewerUserID, operatorUserID)
}
