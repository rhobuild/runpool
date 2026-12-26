// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, network...) }

// network is what would let a job reach what its policy denies.
var network = []Fault{
	{
		Name: "a capsule is made without the gateway that it was asked with",
		File: capsule,
		Old:  "	sandboxed := spec.Sandbox != nil\n",
		New:  "	sandboxed := false\n",
		Test: "TestACapsuleIsMadeBehindItsGateway",
	},
	{
		Name: "the gateway connects to another address than the one that it checked",
		File: proxy,
		Old:  "r.reach(ctx, addr, port)",
		New:  "r.reach(ctx, addrs[0].Unmap(), port)",
		Test: "TestTheAddressCheckedIsTheAddressDialed",
	},
	{
		Name: "the gateway connects to any port",
		File: proxy,
		Old:  "if _, ok := allowedConnectPorts[port]; !ok {",
		New:  "if false {",
		Test: "TestConnectPortPolicy",
	},
	{
		Name: "a policy that cannot be read denies nothing",
		File: proxy,
		Old:  `		return nil, fmt.Errorf("%w: policy unavailable: %v", ErrDenied, err)`,
		New:  "		policy = &egress.Decider{}",
		Test: "TestDeniedWithoutPolicy",
	},
	{
		Name: "a policy that the kernel refused is told as the one in force",
		File: "internal/gateway/policy.go",
		Old: `	if err := apply(next); err != nil {
		return err
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, encoded, 0o600, -1, -1)`,
		New: `	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := atomicfile.Replace(path, encoded, 0o600, -1, -1); err != nil {
		return err
	}
	return apply(next)`,
		Test: "TestAPolicyIsNotWrittenWhenTheKernelRefusesIt",
	},
}
