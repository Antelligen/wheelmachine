package fakeapi

import (
	"fmt"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// The price list of 2026-11-20, as GET /v1/sizes answers it in dollars: a machine's sizes and a deployment's, those that
// cannot be made yet listed with the rest, each saying why.
func defaultSizes() api.SizeList {
	const standard, one, six = "Standard opens later.", "Ultra CPU 1X · 2 GB opens later.", "Ultra CPU 6X · 12 GB opens later."
	machine := func(size string, cpus int, memoryGB, hour, month float64, later string) api.MachineSize {
		s := api.MachineSize{MemoryGB: memoryGB, Size: size, Kind: kindOf(size), Currency: api.CurrencyUSD, PricePerHour: hour, PricePerHourUSD: hour,
			PricePerMonth: api.Ptr(month), PricePerMonthUSD: api.Ptr(month), Available: later == ""}
		if cpus > 0 {
			s.CPUs = api.Ptr(cpus)
		}
		if later != "" {
			s.OpensLater = api.Ptr(later)
		}
		return s
	}
	service := func(size string, vcpus int, memoryGB, hour, month float64, later string) api.DeployPrice {
		p := api.DeployPrice{Size: size, MemoryGB: memoryGB, Kind: kindOf(size), Hour: hour, Month: month, Available: later == ""}
		if vcpus > 0 {
			p.VCPUs = api.Ptr(vcpus)
		}
		if later != "" {
			p.OpensLater = api.Ptr(later)
		}
		return p
	}
	return api.SizeList{Object: "list", Currency: api.CurrencyUSD,
		Data: []api.MachineSize{machine("ultra-1x-2gb", 1, 2, 0.025, 18.25, one), machine("ultra-2x-4gb", 2, 4, 0.05, 36.5, ""),
			machine("ultra-4x-8gb", 4, 8, 0.1, 73, ""), machine("ultra-8x-16gb", 8, 16, 0.2, 146, ""), machine("standard-8x-2gb", 8, 2, 0.023, 16.8, standard),
			machine("standard-8x-4gb", 8, 4, 0.0395, 28.8, standard)},
		CI: []api.MachineSize{machine("ultra-2x-8gb", 2, 8, 0.1, 73, ""), machine("ultra-4x-16gb", 4, 16, 0.2, 146, "CI's 4 CPUs and 16 GB opens later."),
			machine("ultra-8x-32gb", 8, 32, 0.4, 292, "CI's 8 CPUs and 32 GB opens later.")},
		Deploy: []api.DeployPrice{service("standard-1x-256mb", 1, 0.25, 0.0029, 2.1, "Opens later"), service("standard-2x-512mb", 2, 0.5, 0.0058, 4.2, ""),
			service("standard-4x-1gb", 4, 1, 0.0115, 8.4, ""), service("standard-6x-1.5gb", 6, 1.5, 0.0173, 12.6, ""),
			service("standard-8x-2gb", 8, 2, 0.023, 16.8, ""), service("ultra-1x-2gb", 1, 2, 0.025, 18.25, ""),
			service("ultra-2x-4gb", 2, 4, 0.05, 36.5, ""), service("ultra-4x-8gb", 4, 8, 0.1, 73, ""),
			service("ultra-6x-12gb", 6, 12, 0.15, 109.5, ""), service("ultra-8x-16gb", 8, 16, 0.2, 146, "")},
		DeployImages: &api.DeployImagesState{OpensLater: api.Ptr("Opens later")}, DeployGitHub: &api.DeployImagesState{Open: true},
		DeployTCP: &api.DeployTCPState{OpensLater: api.Ptr("Opens later")}}
}

// What a deployment made at a plan comes to, as the API says it of one instance (DeployEstimate), in dollars at the prices this
// list says under deploy: nil for none, and for a size it does not price.
func (s *Server) estimateOf(plan *api.DeployPlan) *api.DeployEstimate {
	if plan == nil {
		return nil
	}
	for _, p := range s.Sizes.Deploy {
		if p.Size == plan.Size {
			hour := strings.TrimRight(fmt.Sprintf("%.4f", p.Hour), "0")
			if i := strings.IndexByte(hour, '.'); len(hour)-i-1 < 2 {
				hour += strings.Repeat("0", 2-(len(hour)-i-1))
			}
			return &api.DeployEstimate{Size: p.Size, Instances: 1, Currency: api.CurrencyUSD, Hour: p.Hour, Month: p.Month,
				Words: fmt.Sprintf("About $%.2f if left on all month: $%s an hour, charged by the second while it runs.", p.Month, hour)}
		}
	}
	return nil
}

// A deployment's new size asked of it, as the API takes one (plan.size): of the sizes this list says under deploy and open now,
// by its new ID or its old; never a preview's, which follows its pull request, nor one made from a type.
func (s *Server) sizeAsked(d *api.Deployment, in *api.DeploySizeChange) (string, *Refusal) {
	bad := func(words string) (string, *Refusal) {
		return "", &Refusal{Status: 400, Code: "invalid_request", Detail: words}
	}
	size := canonicalSize(strings.TrimSpace(in.Size))
	switch {
	case d.Kind == "preview":
		return bad("a preview follows its pull request: change its size on the deployment it was made from")
	case d.Type != nil:
		return bad("one made from a type is the size the type says")
	}
	for _, p := range s.Sizes.Deploy {
		switch {
		case p.Size != size:
		case !p.Available:
			return bad(text(p.OpensLater))
		default:
			return size, nil
		}
	}
	return bad("plan.size is a size as GET /v1/sizes lists them under deploy")
}

// A deployment's size in words, as the API says it in a change: "Standard · CPU 2X · 512 MB"; its ID, of a size this list
// does not have.
func (s *Server) sizeWords(size string) string {
	for _, p := range s.Sizes.Deploy {
		if p.Size == size && p.VCPUs != nil {
			memory := strconv.FormatFloat(p.MemoryGB, 'f', -1, 64) + " GB"
			if p.MemoryGB < 1 {
				memory = strconv.Itoa(int(p.MemoryGB*1024)) + " MB"
			}
			kind := "Ultra"
			if p.Kind == api.SizeStandard {
				kind = "Standard"
			}
			return fmt.Sprintf("%s · CPU %dX · %s", kind, *p.VCPUs, memory)
		}
	}
	return size
}

// A size's kind, by its ID: standard or ultra.
func kindOf(size string) string {
	if strings.HasPrefix(size, "standard-") {
		return api.SizeStandard
	}
	return api.SizeUltra
}

// A size by its new ID, whichever ID it was asked for by: std-2c4g is ultra-2x-4gb, and 2c4g, its name before, is too.
func canonicalSize(size string) string {
	var cpus, gb int
	if n, _ := fmt.Sscanf(strings.TrimPrefix(size, "std-"), "%dc%dg", &cpus, &gb); n == 2 {
		return fmt.Sprintf("ultra-%dx-%dgb", cpus, gb)
	}
	return size
}
