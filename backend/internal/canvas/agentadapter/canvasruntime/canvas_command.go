package canvasruntime

// Shell syntax and the command catalog are shared through agentadapter.
// Error conversion preserves the existing structured tool error contract.
import (
	"errors"

	"yingce/backend/internal/canvas/agentadapter"
)

type canvasCommandSpec = agentadapter.Spec
type canvasCommandStep = agentadapter.Step
type canvasShellStep = canvasCommandStep
type canvasShellConnector = agentadapter.Connector

const (
	canvasShellNone      = agentadapter.ConnectorNone
	canvasShellAnd       = agentadapter.ConnectorAnd
	canvasShellOr        = agentadapter.ConnectorOr
	canvasShellSemicolon = agentadapter.ConnectorSemicolon
	canvasShellSkillDir  = agentadapter.SkillDir
)

var (
	canvasShellNormalizePath         = agentadapter.NormalizePath
	canvasShellLocalID               = agentadapter.LocalID
	canvasShellEncodeArgs            = agentadapter.EncodeArgs[any]
	canvasShellFileNodePath          = agentadapter.FileNodePath
	canvasShellResourceReferenceHint = agentadapter.ResourceReferenceHint
	stringIDs                        = agentadapter.StringIDs
)

func canvasShellError(issue, message string) error {
	return canvasCommandError("command", issue, message)
}

var canvasCommandSpecs = agentadapter.Specs()

func canvasCommandSpecFor(name string) (canvasCommandSpec, bool) { return agentadapter.SpecFor(name) }
func canvasCommandNames(onlySensitive bool) []string             { return agentadapter.Names(onlySensitive) }
func canvasCommandAction(name string) string                     { return agentadapter.Action(name) }

// canvasCommandError 仍是 app 的唯一命令错误出口：参数修复与 HTTP 映射依赖 app
// 自己的错误类型，域包只提供 Field / Issue / Message。
func canvasCommandError(field, issue, message string) error {
	return cloudAgentFieldError(field, issue, message)
}

// canvasCommandCompatError 把域包的结构化错误还原成 app 的参数错误；非命令错误原样返回。
func canvasCommandCompatError(err error) error {
	if err == nil {
		return nil
	}
	var field *agentadapter.FieldError
	if errors.As(err, &field) {
		return cloudAgentFieldError(field.Field, field.Issue, field.Message)
	}
	return err
}

func canvasCommandCompile(raw string) ([]canvasCommandStep, error) {
	return canvasCommandCompileStatements(raw)
}

func canvasCommandCompileStatements(raw string) ([]canvasCommandStep, error) {
	steps, err := agentadapter.CompileStatements(raw)
	return steps, canvasCommandCompatError(err)
}

func canvasCommandTokens(command string) ([]string, error) {
	tokens, err := agentadapter.Tokens(command)
	return tokens, canvasCommandCompatError(err)
}
