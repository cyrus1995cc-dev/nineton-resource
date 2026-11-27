package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"
)

func scannedClaimCode(r *http.Request) string {
	code := r.PathValue("code")
	if !codePattern.MatchString(code) {
		fail(404, "资产不存在或不可申请领用")
	}
	return code
}

func claimable(a Row) bool {
	return a != nil && a["status"] == "空闲" && a["assignee_employee_id"] == nil && str(a["assignee"]) == ""
}

func assetReserved(ctx context.Context, q DBTX, id any) bool {
	return exists(ctx, q, "SELECT i.id FROM asset_flow_items i JOIN asset_flows f ON f.id=i.flow_id WHERE i.asset_id=? AND f.status IN ('pending','approved') LIMIT 1", id)
}

func (a *App) previewScannedClaim(w http.ResponseWriter, r *http.Request) {
	roles(r, "employee", "approver")
	ctx, u, code := r.Context(), actor(r), scannedClaimCode(r)
	if u["employee_id"] == nil {
		fail(403, "请先关联有效员工身份")
	}
	v := one(ctx, a.DB, "SELECT id,asset_code,name,model,status,assignee,assignee_employee_id FROM assets WHERE asset_code=?", code)
	if !claimable(v) {
		fail(404, "资产不存在或不可申请领用")
	}
	if !a.oaEnabled() {
		fail(503, "扫码领用需启用钉钉审批，请联系资产管理员")
	}
	if assetReserved(ctx, a.DB, v["id"]) {
		fail(409, "这台设备已有待处理申请，暂不能重复领用")
	}
	// This scan result is not an asset detail response. Never include ledger or ownership data.
	send(w, 200, Row{"asset_code": v["asset_code"], "name": str(v["name"]), "model": str(v["model"])})
}

func (a *App) createScannedClaim(w http.ResponseWriter, r *http.Request) {
	roles(r, "employee", "approver")
	ctx, u, code := r.Context(), actor(r), scannedClaimCode(r)
	b := body(r)
	note, requestID := text(b["note"], 2000, false), text(b["requestId"], 100, true)
	digest := hash(js(Row{"kind": "scanned_claim", "applicant": u["id"], "assetCode": code, "note": note}))
	status := http.StatusCreated
	result := transaction(ctx, a.DB, func(tx *sql.Tx) Row {
		account := one(ctx, tx, "SELECT employee_id FROM users WHERE id=? AND active=1 AND role IN ('employee','approver') FOR UPDATE", u["id"])
		if account == nil || account["employee_id"] == nil || account["employee_id"] != u["employee_id"] {
			fail(403, "员工身份已变化，请重新登录")
		}
		if old := one(ctx, tx, "SELECT id,request_hash FROM asset_flows WHERE request_id=?", requestID); old != nil {
			if old["request_hash"] != digest {
				fail(409, "请求标识已用于另一份申请")
			}
			status = http.StatusOK
			return flowDetail(ctx, tx, num(old["id"]))
		}
		if !a.oaEnabled() {
			fail(503, "扫码领用需启用钉钉审批，请联系资产管理员")
		}
		e := one(ctx, tx, "SELECT id,name,department FROM employees WHERE id=? AND active=1 AND missing_since IS NULL FOR SHARE", account["employee_id"])
		if e == nil {
			fail(403, "请先关联有效员工身份")
		}
		admin := a.fixedApprover(ctx, tx)
		// The same asset lock is used by dispatch and category-based allocation.
		asset := one(ctx, tx, "SELECT * FROM assets WHERE asset_code=? FOR UPDATE", code)
		if !claimable(asset) {
			fail(404, "资产不存在或不可申请领用")
		}
		if assetReserved(ctx, tx, asset["id"]) {
			fail(409, "这台设备已有待处理申请，暂不能重复领用")
		}
		id := insert(ctx, tx, "INSERT INTO asset_flows(document_no,type,applicant_id,applicant_name,applicant_department,to_assignee,to_department,to_employee_id,note,request_id,request_hash) VALUES (?,'领用',?,?,?,?,?,?,?,?,?)", "pending:"+requestID, u["id"], u["display_name"], str(e["department"]), e["name"], str(e["department"]), e["id"], note, requestID, digest)
		day := time.Now().In(time.FixedZone("CST", 8*3600)).Format("20060102")
		exec(ctx, tx, "UPDATE asset_flows SET document_no=? WHERE id=?", fmt.Sprintf("%s%s%05d", flowPrefixes["领用"], day, id), id)
		exec(ctx, tx, "INSERT INTO asset_flow_items(flow_id,asset_id,asset_code,asset_name,category_path,model,expected_status,expected_location,expected_assignee,expected_department,expected_employee_id) VALUES (?,?,?,?,?,?,?,?,?,?,?)", id, asset["id"], code, str(asset["name"]), str(asset["category_path"]), str(asset["model"]), asset["status"], str(asset["location"]), str(asset["assignee"]), str(asset["department"]), asset["assignee_employee_id"])
		exec(ctx, tx, "INSERT INTO asset_flow_steps(flow_id,sequence,approver_id,approver_name,status) VALUES (?,1,?,?,'pending')", id, admin["id"], admin["display_name"])
		flowLog(ctx, tx, id, "submitted", u, note)
		f := one(ctx, tx, "SELECT * FROM asset_flows WHERE id=?", id)
		notify(ctx, tx, f, "approval_pending", admin["id"], str(admin["display_name"]), 1)
		a.queueOA(ctx, tx, f)
		return flowDetail(ctx, tx, id)
	})
	send(w, status, result)
}
