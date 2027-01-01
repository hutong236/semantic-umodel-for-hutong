// Package jobs 是统一任务入口（架构 §3）：Submit 统一准入（T1 单短事务），
// 并驱动采集 → 转换合成 → 复核提交 → 收尾的执行路径。只有 jobs 能驱动同步写入。
package jobs

// Error 是任务层的稳定错误：HTTP 状态、错误码与脱敏详情，对齐 03-api.md 第 5 节。
type Error struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func jobErr(status int, code, message string, details map[string]any) *Error {
	return &Error{Status: status, Code: code, Message: message, Details: details}
}

func jobBusy() *Error {
	return jobErr(409, "JOB_BUSY", "存在进行中的任务，请稍后再试", nil)
}

func keyReused() *Error {
	return jobErr(409, "KEY_REUSED", "相同的幂等键对应不同的请求内容，禁止复用", nil)
}

func targetInactive() *Error {
	return jobErr(409, "TARGET_INACTIVE", "目标不是当前活动目标，不能受理任务", nil)
}

func trialStale(details map[string]any) *Error {
	return jobErr(409, "TRIAL_STALE", "原始数据或配置已更新，请重新试算", details)
}

func invalidScope(message string) *Error {
	return jobErr(422, "INVALID_SCOPE", message, nil)
}

func notFound(what string) *Error {
	return jobErr(404, "NOT_FOUND", what+"不存在", nil)
}

func sourceFailed(source string, cause error) *Error {
	return jobErr(500, "SOURCE_FAILED", "来源 "+source+" 采集失败", map[string]any{"source": source, "cause": cause.Error()})
}

func conversionFailed(cause error) *Error {
	return jobErr(500, "CONVERSION_FAILED", "转换或合成失败", map[string]any{"cause": cause.Error()})
}
