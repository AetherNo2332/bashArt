import type { ResourceLanguage } from "i18next";

import { frFR as account } from "./messages/areas/account/fr-FR";
import { frFR as canvasA } from "./messages/areas/canvasA/fr-FR";
import { frFR as canvasB } from "./messages/areas/canvasB/fr-FR";
import { frFR as canvasC } from "./messages/areas/canvasC/fr-FR";
import { frFR as canvasPage } from "./messages/areas/canvasPage/fr-FR";
import { frFR as create } from "./messages/areas/create/fr-FR";
import { frFR as drama } from "./messages/areas/drama/fr-FR";
import { frFR as ecommerce } from "./messages/areas/ecommerce/fr-FR";
import { frFR as home } from "./messages/areas/home/fr-FR";
import { frFR as library } from "./messages/areas/library/fr-FR";
import { frFR } from "./messages/fr-FR";

/** 法语：公共目录 + 全部区域命名空间。 */
export const resources: ResourceLanguage = {
    translation: {
        ...frFR,
        home,
        create,
        library,
        account,
        canvasPage,
        canvasA,
        canvasB,
        canvasC,
        drama,
        ecommerce,
    },
};
