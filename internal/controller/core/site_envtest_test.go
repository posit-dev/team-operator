// SPDX-License-Identifier: MIT
// Copyright (c) 2023-2026 Posit Software, PBC

package core

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	corev1beta1 "github.com/posit-dev/team-operator/api/core/v1beta1"
	"github.com/posit-dev/team-operator/api/product"
)

var _ = Describe("Site Controller (envtest)", func() {

	Context("When creating a Site CR", func() {
		It("Should be able to create and retrieve a Site CR", func() {
			By("Creating a test namespace")
			testNamespace := "envtest-site-ns"
			ns := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: testNamespace,
				},
			}
			// Namespace might already exist from another test
			err := k8sClient.Create(ctx, ns)
			if err != nil && !isAlreadyExistsError(err) {
				Expect(err).NotTo(HaveOccurred())
			}

			By("Creating a Site CR")
			siteName := "test-site-envtest"
			site := &corev1beta1.Site{
				TypeMeta: metav1.TypeMeta{
					APIVersion: "core.posit.team/v1beta1",
					Kind:       "Site",
				},
				ObjectMeta: metav1.ObjectMeta{
					Name:      siteName,
					Namespace: testNamespace,
				},
				Spec: corev1beta1.SiteSpec{
					WorkloadSecret: corev1beta1.SecretConfig{
						VaultName: "workload-vault",
						Type:      product.SiteSecretTest,
					},
					MainDatabaseCredentialSecret: corev1beta1.SecretConfig{
						VaultName: "test-vault",
						Type:      product.SiteSecretTest,
					},
					Flightdeck: corev1beta1.InternalFlightdeckSpec{
						Image: "test-image:latest",
					},
				},
			}
			Expect(k8sClient.Create(ctx, site)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, site)).To(Succeed())
			})

			By("Verifying the Site CR was created")
			siteKey := types.NamespacedName{Name: siteName, Namespace: testNamespace}
			createdSite := &corev1beta1.Site{}
			Expect(k8sClient.Get(ctx, siteKey, createdSite)).To(Succeed())

			Expect(createdSite.Name).To(Equal(siteName))
			Expect(createdSite.Namespace).To(Equal(testNamespace))
		})
	})

	Context("When testing Connect CRD", func() {
		It("Should be able to create a Connect resource directly", func() {
			testNamespace := "posit-team"
			connectName := "test-connect-envtest"

			connect := &corev1beta1.Connect{
				TypeMeta: metav1.TypeMeta{
					APIVersion: "core.posit.team/v1beta1",
					Kind:       "Connect",
				},
				ObjectMeta: metav1.ObjectMeta{
					Name:      connectName,
					Namespace: testNamespace,
				},
				Spec: corev1beta1.ConnectSpec{
					Debug:    false,
					Replicas: 1,
				},
			}
			Expect(k8sClient.Create(ctx, connect)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, connect)).To(Succeed())
			})

			By("Verifying the Connect CR was created")
			connectKey := types.NamespacedName{Name: connectName, Namespace: testNamespace}
			createdConnect := &corev1beta1.Connect{}
			Expect(k8sClient.Get(ctx, connectKey, createdConnect)).To(Succeed())

			Expect(createdConnect.Name).To(Equal(connectName))
			Expect(createdConnect.Spec.Replicas).To(Equal(1))
		})

		It("Should validate topologySpreadConstraints at admission", func() {
			newConnect := func(name string, c corev1.TopologySpreadConstraint) *corev1beta1.Connect {
				return &corev1beta1.Connect{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "posit-team"},
					Spec: corev1beta1.ConnectSpec{
						Replicas:                  1,
						TopologySpreadConstraints: []corev1.TopologySpreadConstraint{c},
					},
				}
			}
			// Clean up even if a rule stops rejecting, so a stray object can't break later tests.
			expectRejected := func(obj client.Object, msgs ...string) {
				DeferCleanup(func() {
					Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, obj))).To(Succeed())
				})
				err := k8sClient.Create(ctx, obj)
				Expect(err).To(HaveOccurred(), "%T %s", obj, obj.GetName())
				for _, msg := range msgs {
					Expect(err).To(MatchError(ContainSubstring(msg)), "%T %s", obj, obj.GetName())
				}
			}
			minDomains := int32(2)
			zeroMinDomains := int32(0)

			expectRejected(newConnect("tsc-min-domains", corev1.TopologySpreadConstraint{
				MaxSkew: 1, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.ScheduleAnyway, MinDomains: &minDomains,
			}), "minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule")

			expectRejected(newConnect("tsc-min-domains-zero", corev1.TopologySpreadConstraint{
				MaxSkew: 1, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule, MinDomains: &zeroMinDomains,
			}), "minDomains must be >= 1")

			expectRejected(newConnect("tsc-max-skew", corev1.TopologySpreadConstraint{
				MaxSkew: 0, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule,
			}), "maxSkew >= 1")

			expectRejected(newConnect("tsc-topology-key", corev1.TopologySpreadConstraint{
				MaxSkew: 1, WhenUnsatisfiable: corev1.DoNotSchedule,
			}), "non-empty topologyKey")

			expectRejected(&corev1beta1.Site{
				ObjectMeta: metav1.ObjectMeta{Name: "tsc-site-max-skew", Namespace: "posit-team"},
				Spec: corev1beta1.SiteSpec{
					Connect: corev1beta1.InternalConnectSpec{
						TopologySpreadConstraints: []corev1.TopologySpreadConstraint{{
							MaxSkew: 0, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule,
						}},
					},
				},
			}, "maxSkew >= 1")

			// Each field carries its own copy of the rules, so check every product and Site field rejects.
			bad := []corev1.TopologySpreadConstraint{
				{MaxSkew: 0, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule},
				{MaxSkew: 1, TopologyKey: "kubernetes.io/hostname", WhenUnsatisfiable: corev1.ScheduleAnyway, MinDomains: &minDomains},
			}
			meta := func(name string) metav1.ObjectMeta {
				return metav1.ObjectMeta{Name: name, Namespace: "posit-team"}
			}
			for _, obj := range []client.Object{
				&corev1beta1.Workbench{ObjectMeta: meta("tsc-wb"), Spec: corev1beta1.WorkbenchSpec{TopologySpreadConstraints: bad}},
				&corev1beta1.PackageManager{ObjectMeta: meta("tsc-pm"), Spec: corev1beta1.PackageManagerSpec{TopologySpreadConstraints: bad}},
				&corev1beta1.Chronicle{ObjectMeta: meta("tsc-chr"), Spec: corev1beta1.ChronicleSpec{TopologySpreadConstraints: bad}},
				&corev1beta1.Flightdeck{ObjectMeta: meta("tsc-fd"), Spec: corev1beta1.FlightdeckSpec{TopologySpreadConstraints: bad}},
				&corev1beta1.Site{ObjectMeta: meta("tsc-site-wb"), Spec: corev1beta1.SiteSpec{Workbench: corev1beta1.InternalWorkbenchSpec{TopologySpreadConstraints: bad}}},
				&corev1beta1.Site{ObjectMeta: meta("tsc-site-pm"), Spec: corev1beta1.SiteSpec{PackageManager: corev1beta1.InternalPackageManagerSpec{TopologySpreadConstraints: bad}}},
				&corev1beta1.Site{ObjectMeta: meta("tsc-site-chr"), Spec: corev1beta1.SiteSpec{Chronicle: corev1beta1.InternalChronicleSpec{TopologySpreadConstraints: bad}}},
				&corev1beta1.Site{ObjectMeta: meta("tsc-site-fd"), Spec: corev1beta1.SiteSpec{Flightdeck: corev1beta1.InternalFlightdeckSpec{TopologySpreadConstraints: bad}}},
			} {
				expectRejected(obj, "maxSkew >= 1", "minDomains must be >= 1 and requires whenUnsatisfiable: DoNotSchedule")
			}

			valid := newConnect("tsc-valid", corev1.TopologySpreadConstraint{
				MaxSkew: 1, TopologyKey: "kubernetes.io/arch", WhenUnsatisfiable: corev1.DoNotSchedule, MinDomains: &minDomains,
			})
			Expect(k8sClient.Create(ctx, valid)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, valid)).To(Succeed())
			})
		})
		It("Should map legacy runtime pairs after the API server fills in the repo default", func() {
			// The repo field has a CRD default, so a stored object never has an empty repo: the mapping has to
			// recognise the defaulted value (and the old default an existing object still stores).
			for name, repo := range map[string]string{
				"runtime-repo-omitted": "",
				"runtime-repo-legacy":  "ghcr.io/rstudio/content-pro",
			} {
				connect := &corev1beta1.Connect{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "posit-team"},
					Spec: corev1beta1.ConnectSpec{
						Replicas: 1,
						AdditionalRuntimeImages: []corev1beta1.ConnectRuntimeImageSpec{{
							RVersion: "4.4.1", PyVersion: "3.12.4", OSVersion: "ubuntu2204", QuartoVersion: "1.4.557", Repo: repo,
						}},
					},
				}
				Expect(k8sClient.Create(ctx, connect)).To(Succeed())
				DeferCleanup(func() {
					Expect(k8sClient.Delete(ctx, connect)).To(Succeed())
				})

				stored := &corev1beta1.Connect{}
				Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "posit-team"}, stored)).To(Succeed())
				Expect(stored.Spec.AdditionalRuntimeImages[0].Repo).NotTo(BeEmpty(), name)

				runtimeYAML, err := stored.DefaultRuntimeYAML()
				Expect(err).NotTo(HaveOccurred())
				Expect(runtimeYAML).NotTo(ContainSubstring("R4.4.1-python3.12.4"), name)
				Expect(runtimeYAML).NotTo(ContainSubstring("r4.4.1-py3.12.4"), name)
				Expect(stored.UnrecognisedRuntimeImages()).To(BeEmpty(), name)
			}
		})
	})

	Context("When testing Workbench CRD", func() {
		It("Should be able to create a Workbench resource directly", func() {
			testNamespace := "posit-team"
			workbenchName := "test-workbench-envtest"

			workbench := &corev1beta1.Workbench{
				TypeMeta: metav1.TypeMeta{
					APIVersion: "core.posit.team/v1beta1",
					Kind:       "Workbench",
				},
				ObjectMeta: metav1.ObjectMeta{
					Name:      workbenchName,
					Namespace: testNamespace,
				},
				Spec: corev1beta1.WorkbenchSpec{
					Replicas: 1,
				},
			}
			Expect(k8sClient.Create(ctx, workbench)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, workbench)).To(Succeed())
			})

			By("Verifying the Workbench CR was created")
			workbenchKey := types.NamespacedName{Name: workbenchName, Namespace: testNamespace}
			createdWorkbench := &corev1beta1.Workbench{}
			Expect(k8sClient.Get(ctx, workbenchKey, createdWorkbench)).To(Succeed())

			Expect(createdWorkbench.Name).To(Equal(workbenchName))
			Expect(createdWorkbench.Spec.Replicas).To(Equal(1))
		})
	})

	Context("When testing PackageManager CRD", func() {
		It("Should be able to create a PackageManager resource directly", func() {
			testNamespace := "posit-team"
			pmName := "test-pm-envtest"

			pm := &corev1beta1.PackageManager{
				TypeMeta: metav1.TypeMeta{
					APIVersion: "core.posit.team/v1beta1",
					Kind:       "PackageManager",
				},
				ObjectMeta: metav1.ObjectMeta{
					Name:      pmName,
					Namespace: testNamespace,
				},
				Spec: corev1beta1.PackageManagerSpec{
					Replicas: 1,
				},
			}
			Expect(k8sClient.Create(ctx, pm)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, pm)).To(Succeed())
			})

			By("Verifying the PackageManager CR was created")
			pmKey := types.NamespacedName{Name: pmName, Namespace: testNamespace}
			createdPM := &corev1beta1.PackageManager{}
			Expect(k8sClient.Get(ctx, pmKey, createdPM)).To(Succeed())

			Expect(createdPM.Name).To(Equal(pmName))
			Expect(createdPM.Spec.Replicas).To(Equal(1))
		})
	})
})

// Helper to check if error is "already exists"
func isAlreadyExistsError(err error) bool {
	if err == nil {
		return false
	}
	return client.IgnoreAlreadyExists(err) == nil
}
