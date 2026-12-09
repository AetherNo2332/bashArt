package main

import (
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func prepareStep13Domains(repo *repository.Repository, svc *service.Service, dataDir string) error {
	storageRuntime, err := newStorageRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.StorageApplication = storageRuntime
	resources, err := newResourceRuntime(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.ResourceService = resources
	migrator, err := newLegacyStorageMigrator(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.LegacyStorageMigrator = migrator
	ecommerceStart, err := prepareEcommerceDomains(repo, svc, dataDir)
	if err != nil {
		return err
	}
	svc.AddDomainWorkerStarters(resources.StartWorkers, ecommerceStart)
	return nil
}
