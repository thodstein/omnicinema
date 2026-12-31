/// <reference path="../pb_data/types.d.ts" />
migrate(
  (app) => {
    const users = app.findCollectionByNameOrId("users");
    const collection = new Collection({
      name: "omnicinema_sync",
      type: "base",
      listRule: "@request.auth.id != '' && user = @request.auth.id",
      viewRule: "@request.auth.id != '' && user = @request.auth.id",
      createRule: "@request.auth.id != '' && user = @request.auth.id && @request.body.user = @request.auth.id",
      updateRule: "@request.auth.id != '' && user = @request.auth.id && @request.body.user = @request.auth.id",
      deleteRule: "@request.auth.id != '' && user = @request.auth.id",
      fields: [
        {
          name: "user",
          type: "relation",
          required: true,
          collectionId: users.id,
          cascadeDelete: true,
          maxSelect: 1,
        },
        {
          name: "state",
          type: "text",
          required: true,
          max: 5000000,
        },
        {
          name: "updated_at",
          type: "number",
          required: true,
        },
      ],
      indexes: [
        "CREATE INDEX `idx_omnicinema_sync_user_updated` ON `omnicinema_sync` (`user`, `updated_at`)",
      ],
    });
    app.save(collection);
  },
  (app) => {
    const collection = app.findCollectionByNameOrId("omnicinema_sync");
    app.delete(collection);
  },
);
