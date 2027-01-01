package files

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// Delete removes a file, its renditions and the bytes behind them.
//
// Rows and the storage counter move together in one transaction; the
// objects are removed afterwards on a best-effort basis. The asymmetry is
// deliberate — a backend that is briefly unreachable must not block the
// delete or leave the counter overstating what the instance holds. An
// object that outlives its row is unreferenced and costs only space.
func (i *Instance) Delete(ctx context.Context, id types.IDV7) error {
	f, err := i.Get(ctx, id)
	if err != nil {
		return err
	}
	return i.remove(ctx, f, nil)
}

// deleteCheck is run in the transaction deleting a file, before anything is
// deleted: an error leaves the file as it is.
type deleteCheck func(ctx context.Context, q repository.TXQuerier) error

// remove deletes a file as [Instance.Delete] does, if check (nil for none)
// lets it.
func (i *Instance) remove(ctx context.Context, f *File, check deleteCheck) error {
	id := f.ID()
	variants, err := i.GetVariants(ctx, id)
	if err != nil {
		return err
	}

	if err = i.deleteRows(ctx, f, check); err != nil {
		return err
	}

	drv, err := i.storage.Driver(f.Storage())
	if err != nil {
		i.logger.Warn(
			"storage is unavailable, leaving objects behind",
			zap.String("file_id", id.String()),
			zap.String("storage_id", f.Storage().String()),
			zap.Error(err),
		)
		return nil
	}
	for _, v := range variants {
		i.deleteObject(ctx, drv, v.Path())
	}
	i.deleteObject(ctx, drv, f.Path())
	return nil
}

// deleteObject removes one object, logging rather than returning failure.
func (i *Instance) deleteObject(ctx context.Context, drv storer.Driver, path string) {
	if err := drv.Delete(ctx, path); err != nil {
		i.logger.Warn("failed to delete stored object", zap.String("path", path), zap.Error(err))
	}
}

// deleteRows drops the file and its variants, giving the storage counter
// back every byte they were accounted for.
//
// A pending row never credited the counter, so only ready files are
// debited — subtracting a reservation that was never added would trip the
// non-negative constraint on used_bytes.
func (i *Instance) deleteRows(ctx context.Context, f *File, check deleteCheck) error {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), txs...)

	if check != nil {
		if err = check(ctx, q); err != nil {
			return err
		}
	}

	variantBytes, err := q.SumFileVariantBytes(ctx, f.ID())
	if err != nil {
		i.logger.Warn("failed to sum variant bytes", zap.String("file_id", f.ID().String()), zap.Error(err))
		return db.Error(err)
	}

	if err = q.DeleteFileVariants(ctx, f.ID()); err != nil {
		i.logger.Warn("failed to delete file variants", zap.String("file_id", f.ID().String()), zap.Error(err))
		return db.Error(err)
	}

	if err = q.DeleteFile(ctx, f.ID()); err != nil {
		i.logger.Warn("failed to delete file", zap.String("file_id", f.ID().String()), zap.Error(err))
		return db.Error(err)
	}

	stored := variantBytes
	if f.IsReady() {
		stored += f.SizeBytes()
	}
	if err = i.addStorageBytes(ctx, q, f.Storage(), -stored); err != nil {
		return err
	}
	if err = i.fileChange(ctx, txs[0], f, integrationevents.FileDeleted, f.SizeBytes()); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}
