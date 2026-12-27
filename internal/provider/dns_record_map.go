package provider

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Pulsenote/terraform-provider-pulsenote/internal/client"
)

// dnsRecordKeys are the keys of dns_record_map: the records Pulsenote asks
// every domain to publish. SES Easy DKIM always issues three tokens.
var dnsRecordKeys = []string{"ownership", "dkim_1", "dkim_2", "dkim_3", "mail_from_mx", "mail_from_spf", "dmarc"}

const dnsRecordMapDescription = "The same records as `dns_records`, keyed by a fixed name: `ownership`, `dkim_1`, `dkim_2`, `dkim_3`, `mail_from_mx`, `mail_from_spf` and `dmarc`. " +
	"The keys are known when you plan, before the domain exists, so this is the attribute to `for_each` over in a single `terraform apply` " +
	"(`for_each` over `dns_records` would need the domain to exist first)."

// dnsRecordKey names a record by what it is for. The API describes records
// with a free-text purpose, so match on type and name shape, not on wording.
func dnsRecordKey(rec client.DNSRecord, dkimSeen int) string {
	name := strings.ToLower(rec.Name)
	switch {
	case rec.Type == "TXT" && strings.HasPrefix(name, "_pulsenote."):
		return "ownership"
	case rec.Type == "CNAME" && strings.Contains(name, "._domainkey."):
		return fmt.Sprintf("dkim_%d", dkimSeen+1)
	case rec.Type == "MX":
		return "mail_from_mx"
	case rec.Type == "TXT" && strings.HasPrefix(name, "_dmarc."):
		return "dmarc"
	case rec.Type == "TXT" && strings.HasPrefix(strings.ToLower(rec.Value), "v=spf1"):
		return "mail_from_spf"
	}
	// Anything new the API starts returning keeps a stable, readable key.
	return strings.ToLower(rec.Type) + "_" + strings.NewReplacer(".", "_", "-", "_").Replace(strings.TrimSuffix(name, "."))
}

func dnsRecordMapValue(records []client.DNSRecord) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make(map[string]attr.Value, len(records))
	dkim := 0
	for _, rec := range records {
		key := dnsRecordKey(rec, dkim)
		if strings.HasPrefix(key, "dkim_") {
			dkim++
		}
		prio := types.Int64Null()
		if rec.Priority != nil {
			prio = types.Int64Value(int64(*rec.Priority))
		}
		obj, d := types.ObjectValue(dnsRecordAttrTypes, map[string]attr.Value{
			"name":     types.StringValue(rec.Name),
			"type":     types.StringValue(rec.Type),
			"value":    types.StringValue(rec.Value),
			"purpose":  types.StringValue(rec.Purpose),
			"priority": prio,
		})
		diags.Append(d...)
		elems[key] = obj
	}
	m, d := types.MapValue(dnsRecordObjectType, elems)
	diags.Append(d...)
	return m, diags
}
