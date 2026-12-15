package printdata

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestInspectJob(t *testing.T) {
	status := uel + "@PJL INFO ID\r\n" + uel
	statusBurst := status + strings.Repeat(uel+"@PJL INFO STATUS\r\n"+uel, 4)
	pjl := uel + "@PJL ENTER LANGUAGE=PCL\r\n"
	zjs := "JZJZ" + zjRecord(0, "") + zjRecord(5, uel+zjRecord(1, "")) + zjRecord(1, "")
	for _, test := range []struct {
		name string
		data string
		want JobKind
	}{
		{"status only", statusBurst, PJLStatusQuery},
		{"blank UEL", uel, PJLStatusQuery},
		{"status followed by page", status + pjl + "page" + uel, CompleteJob},
		{"UEL with PJL trailer", pjl + "page" + uel + "@PJL EOJ\r\n", CompleteJob},
		{"opening UEL only", pjl + "partial page", IncompleteJob},
		{"UEL inside a payload", pjl + "page" + uel + "partial page", IncompleteJob},
		{"ZjStream", zjs, CompleteJob},
		{"PJL wrapped ZjStream", uel + "@PJL ENTER LANGUAGE=ZJS\r\n" + zjs + uel + "@PJL EOJ\r\n" + uel, CompleteJob},
		{"truncated ZjStream with embedded markers", zjs[:len(zjs)-16], IncompleteJob},
		{"ZjStream with trailing garbage", zjs + "garbage", IncompleteJob},
		{"unframed RAW", "^XA^FO20,20^FDLabel^FS^XZ", UnframedJob},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := InspectJob([]byte(test.data)); got != test.want {
				t.Fatalf("InspectJob = %d, want %d", got, test.want)
			}
		})
	}
}

func zjRecord(kind uint32, payload string) string {
	header := make([]byte, 16)
	binary.BigEndian.PutUint32(header[:4], uint32(len(header)+len(payload)))
	binary.BigEndian.PutUint32(header[4:8], kind)
	copy(header[14:], "ZZ")
	return string(header) + payload
}
