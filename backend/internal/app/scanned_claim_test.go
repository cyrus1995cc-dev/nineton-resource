package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScannedClaimApprovesOnlyTheScannedAsset(t *testing.T) {
	a, admin, applicant, _ := requisitionFixture(t)
	ctx := context.Background()
	adminEmployee, _ := directorySSOEmployee(t, a, "claim-admin", "管理员")
	exec(ctx, a.DB, "UPDATE users SET employee_id=NULL,active=0 WHERE employee_id=?", adminEmployee)
	exec(ctx, a.DB, "UPDATE users SET employee_id=? WHERE id=?", adminEmployee, a.Config.FixedApproverID)
	otherEmployee, _ := directorySSOEmployee(t, a, "claim-other", "其他员工")
	login := a.session(ctx, a.DB, one(ctx, a.DB, userJoin+"WHERE u.employee_id=?", otherEmployee))
	other := testClient{t: t, handler: a.Handler(), token: str(login["token"])}
	exec(ctx, a.DB, "UPDATE assets SET status='在用',assignee='其他员工',assignee_employee_id=? WHERE asset_code='REQ-003'", otherEmployee)

	path := "/api/assets/REQ-002/claim" // REQ-001 is an earlier, equally eligible asset of the same category.
	applicant.call("GET", path, nil, 503)
	applicant.call("POST", path, Row{"requestId": "disabled"}, 503)
	a.Config.DingCorp, a.Config.DingID, a.Config.DingSecret = "test-corp", "app", "secret"
	a.Config.DingAgentID, a.Config.DingProcessCode, a.Config.DingApprovalEnabled = 123, "PROC-CLAIM", true
	remoteStatus, operator, decision := "RUNNING", "claim-admin", "agree"
	created := 0
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1.0/oauth2/accessToken":
			send(w, 200, Row{"accessToken": "test-token", "expireIn": 7200})
		case r.URL.Path == "/v1.0/workflow/processInstances" && r.Method == "POST":
			b := body(r)
			if b["originatorUserId"] != "demand-owner" || js(b["approvers"]) != `[{"actionType":"NONE","userIds":["claim-admin"]}]` {
				t.Error("scanned claims must be approved by the fixed administrator")
			}
			if fields := js(b["formComponentValues"]); !strings.Contains(fields, "REQ-002") || strings.Contains(fields, "REQ-001") || strings.Contains(fields, "按设备类别申请") {
				t.Error("DingTalk did not identify the exact device", fields)
			}
			created++
			send(w, 200, Row{"instanceId": "native-claim-" + str(created)})
		case r.URL.Path == "/v1.0/workflow/processInstances" && r.Method == "GET":
			send(w, 200, Row{"result": Row{"status": remoteStatus, "result": decision, "originatorUserId": "demand-owner", "operationRecords": []Row{{"userId": operator, "result": strings.ToUpper(decision)}}}})
		default:
			t.Error("unexpected DingTalk route", r.URL.Path)
			send(w, 404, Row{})
		}
	}))
	defer remote.Close()
	a.Config.DingAPI = remote.URL

	applicant.call("GET", "/api/assets/REQ-002", nil, 404)
	applicant.call("GET", "/api/assets/REQ-003/claim", nil, 404)
	applicant.call("POST", "/api/assets/REQ-003/claim", Row{"requestId": "cannot-claim-in-use"}, 404)
	if preview := applicant.call("GET", path, nil, 200); len(preview) != 3 || preview["asset_code"] != "REQ-002" || preview["name"] != "电脑" || preview["model"] == nil {
		t.Fatal("unexpected scan preview", preview)
	}
	before := js(rows(ctx, a.DB, "SELECT * FROM assets ORDER BY asset_code"))
	input := Row{"requestId": "scanned-exact", "note": "办公", "toEmployeeId": otherEmployee}
	detail := applicant.call("POST", path, input, 201)
	f := detail["flow"].(map[string]any)
	id := num(f["id"])
	flowPath := "/api/flows/" + str(id)
	if f["status"] != "pending" || f["to_assignee"] != "员工甲" || num(f["to_employee_id"]) == otherEmployee || detail["requisition"] != nil || detail["oa"] == nil || !strings.Contains(js(detail["items"]), "REQ-002") {
		t.Fatal("claim does not bind exact equipment and the signed-in employee", detail)
	}
	applicant.call("POST", path, input, 200)
	applicant.call("POST", "/api/assets/REQ-001/claim", input, 409)
	other.call("POST", path, Row{"requestId": "another-employee"}, 409)
	other.call("GET", path, nil, 409)
	other.call("GET", flowPath, nil, 404)
	admin.call("POST", flowPath+"/allocation", Row{"expectedVersion": 1, "assetCodes": []string{"REQ-001"}}, 404)
	admin.call("POST", flowPath+"/approve", Row{}, 409)
	a.syncOneApproval(ctx, id)
	remoteStatus, operator = "COMPLETED", "claim-other"
	a.syncOneApproval(ctx, id)
	if after := js(rows(ctx, a.DB, "SELECT * FROM assets ORDER BY asset_code")); after != before {
		t.Fatal("submission or the wrong DingTalk approver changed the ledger")
	}
	operator = "claim-admin"
	a.syncOneApproval(ctx, id)
	a.syncOneApproval(ctx, id)
	finished := applicant.call("GET", flowPath, nil, 200)
	if created != 1 || finished["flow"].(map[string]any)["status"] != "completed" || finished["oa"].(map[string]any)["state"] != "done" {
		t.Fatal("verified approval did not complete the claim once", finished)
	}
	asset := applicant.call("GET", "/api/assets/REQ-002", nil, 200)
	if asset["status"] != "在用" || asset["assignee"] != "员工甲" || asset["department"] != "研发部" || num(applicant.call("GET", "/api/stats", nil, 200)["total"]) != 1 {
		t.Fatal("scanned equipment is missing from the ledger or applicant's assets", asset)
	}
	if one(ctx, a.DB, "SELECT status FROM assets WHERE asset_code='REQ-001'")["status"] != "空闲" || num(one(ctx, a.DB, "SELECT COUNT(*) n FROM asset_events WHERE flow_id=? AND asset_code='REQ-002'", id)["n"]) != 1 {
		t.Fatal("approval affected another device or issued the same device twice")
	}
	notice := one(ctx, a.DB, "SELECT payload_json FROM notification_outbox WHERE flow_id=? AND kind='completed'", id)
	if s := str(notice["payload_json"]); !strings.Contains(s, "REQ-002") || !strings.Contains(s, "员工甲名下") {
		t.Fatal("completion notice must identify the device and recipient", s)
	}

	exec(ctx, a.DB, "UPDATE assets SET status='空闲',assignee='',assignee_employee_id=NULL WHERE asset_code='REQ-002'")
	remoteStatus, decision = "COMPLETED", "refuse"
	declined := applicant.call("POST", path, Row{"requestId": "scanned-refused"}, 201)
	declinedID := num(declined["flow"].(map[string]any)["id"])
	a.syncOneApproval(ctx, declinedID)
	if one(ctx, a.DB, "SELECT status FROM asset_flows WHERE id=?", declinedID)["status"] != "rejected" {
		t.Fatal("refusal did not close the claim")
	}
	other.call("GET", path, nil, 200)
	withdrawn := applicant.call("POST", path, Row{"requestId": "scanned-withdrawn"}, 201)
	withdrawnID := num(withdrawn["flow"].(map[string]any)["id"])
	applicant.call("POST", "/api/flows/"+str(withdrawnID)+"/withdraw", Row{}, 200)
	other.call("GET", path, nil, 200)
}
