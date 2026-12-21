/** The global namespace for the app */
declare namespace App {
  /** Theme namespace */
  namespace Theme {
    type ColorPaletteNumber = import('@sa/color').ColorPaletteNumber;

    /** Theme setting */
    interface ThemeSetting {
      /** Theme scheme */
      themeScheme: UnionKey.ThemeScheme;
      /** grayscale mode */
      grayscale: boolean;
      /** colour weakness mode */
      colourWeakness: boolean;
      /** Whether to recommend color */
      recommendColor: boolean;
      /** Theme color */
      themeColor: string;
      /** Other color */
      otherColor: OtherColor;
      /** Whether info color is followed by the primary color */
      isInfoFollowPrimary: boolean;
      /** Layout */
      layout: {
        /** Layout mode */
        mode: UnionKey.ThemeLayoutMode;
        /** Scroll mode */
        scrollMode: UnionKey.ThemeScrollMode;
        /**
         * Whether to reverse the horizontal mix
         *
         * if true, the vertical child level menus in left and horizontal first level menus in top
         */
        reverseHorizontalMix: boolean;
      };
      /** Page */
      page: {
        /** Whether to show the page transition */
        animate: boolean;
        /** Page animate mode */
        animateMode: UnionKey.ThemePageAnimateMode;
      };
      /** Header */
      header: {
        /** Header height */
        height: number;
        /** Header breadcrumb */
        breadcrumb: {
          /** Whether to show the breadcrumb */
          visible: boolean;
          /** Whether to show the breadcrumb icon */
          showIcon: boolean;
        };
        /** Multilingual */
        multilingual: {
          /** Whether to show the multilingual */
          visible: boolean;
        };
        /** Global search */
        globalSearch: {
          /** Whether to show the global search */
          visible: boolean;
        };
      };
      /** Tab */
      tab: {
        /** Whether to show the tab */
        visible: boolean;
        /**
         * Whether to cache the tab
         *
         * If cache, the tabs will get from the local storage when the page is refreshed
         */
        cache: boolean;
        /** Tab height */
        height: number;
        /** Tab mode */
        mode: UnionKey.ThemeTabMode;
      };
      /** Fixed header and tab */
      fixedHeaderAndTab: boolean;
      /** Sider */
      sider: {
        /** Inverted sider */
        inverted: boolean;
        /** Sider width */
        width: number;
        /** Collapsed sider width */
        collapsedWidth: number;
        /** Sider width when the layout is 'vertical-mix' or 'horizontal-mix' */
        mixWidth: number;
        /** Collapsed sider width when the layout is 'vertical-mix' or 'horizontal-mix' */
        mixCollapsedWidth: number;
        /** Child menu width when the layout is 'vertical-mix' or 'horizontal-mix' */
        mixChildMenuWidth: number;
      };
      /** Footer */
      footer: {
        /** Whether to show the footer */
        visible: boolean;
        /** Whether fixed the footer */
        fixed: boolean;
        /** Footer height */
        height: number;
        /** Whether float the footer to the right when the layout is 'horizontal-mix' */
        right: boolean;
      };
      /** Watermark */
      watermark: {
        /** Whether to show the watermark */
        visible: boolean;
        /** Watermark text */
        text: string;
        /** Whether to use user name as watermark text */
        enableUserName: boolean;
      };
      /** define some theme settings tokens, will transform to css variables */
      tokens: {
        light: ThemeSettingToken;
        dark?: {
          [K in keyof ThemeSettingToken]?: Partial<ThemeSettingToken[K]>;
        };
      };
    }

    interface OtherColor {
      info: string;
      success: string;
      warning: string;
      error: string;
    }

    interface ThemeColor extends OtherColor {
      primary: string;
    }

    type ThemeColorKey = keyof ThemeColor;

    type ThemePaletteColor = {
      [key in ThemeColorKey | `${ThemeColorKey}-${ColorPaletteNumber}`]: string;
    };

    type BaseToken = Record<string, Record<string, string>>;

    interface ThemeSettingTokenColor {
      /** the progress bar color, if not set, will use the primary color */
      nprogress?: string;
      container: string;
      layout: string;
      inverted: string;
      'base-text': string;
    }

    interface ThemeSettingTokenBoxShadow {
      header: string;
      sider: string;
      tab: string;
    }

    interface ThemeSettingToken {
      colors: ThemeSettingTokenColor;
      boxShadow: ThemeSettingTokenBoxShadow;
    }

    type ThemeTokenColor = ThemePaletteColor & ThemeSettingTokenColor;

    /** Theme token CSS variables */
    type ThemeTokenCSSVars = {
      colors: ThemeTokenColor & { [key: string]: string };
      boxShadow: ThemeSettingTokenBoxShadow & { [key: string]: string };
    };
  }

  /** Global namespace */
  namespace Global {
    type VNode = import('vue').VNode;
    type RouteLocationNormalizedLoaded = import('vue-router').RouteLocationNormalizedLoaded;
    type RouteKey = import('@elegant-router/types').RouteKey;
    type RouteMap = import('@elegant-router/types').RouteMap;
    type RoutePath = import('@elegant-router/types').RoutePath;
    type LastLevelRouteKey = import('@elegant-router/types').LastLevelRouteKey;

    /** The global header props */
    interface HeaderProps {
      /** Whether to show the logo */
      showLogo?: boolean;
      /** Whether to show the menu toggler */
      showMenuToggler?: boolean;
      /** Whether to show the menu */
      showMenu?: boolean;
    }

    /** The global menu */
    type Menu = {
      /**
       * The menu key
       *
       * Equal to the route key
       */
      key: string;
      /** The menu label */
      label: string;
      /** The menu i18n key */
      i18nKey?: I18n.I18nKey | null;
      /** The route key */
      routeKey: RouteKey;
      /** The route path */
      routePath: RoutePath;
      /** The menu icon */
      icon?: () => VNode;
      /** The menu children */
      children?: Menu[];
    };

    type Breadcrumb = Omit<Menu, 'children'> & {
      options?: Breadcrumb[];
    };

    /** Tab route */
    type TabRoute = Pick<RouteLocationNormalizedLoaded, 'name' | 'path' | 'meta'> &
      Partial<Pick<RouteLocationNormalizedLoaded, 'fullPath' | 'query' | 'matched'>>;

    /** The global tab */
    type Tab = {
      /** The tab id */
      id: string;
      /** The tab label */
      label: string;
      /**
       * The new tab label
       *
       * If set, the tab label will be replaced by this value
       */
      newLabel?: string;
      /**
       * The old tab label
       *
       * when reset the tab label, the tab label will be replaced by this value
       */
      oldLabel?: string;
      /** The tab route key */
      routeKey: LastLevelRouteKey;
      /** The tab route path */
      routePath: RouteMap[LastLevelRouteKey];
      /** The tab route full path */
      fullPath: string;
      /** The tab fixed index */
      fixedIndex?: number | null;
      /**
       * Tab icon
       *
       * Iconify icon
       */
      icon?: string;
      /**
       * Tab local icon
       *
       * Local icon
       */
      localIcon?: string;
      /** I18n key */
      i18nKey?: I18n.I18nKey | null;
    };

    /** Form rule */
    type FormRule = import('element-plus').FormItemRule;

    /** The global dropdown key */
    type DropdownKey = 'closeCurrent' | 'closeOther' | 'closeLeft' | 'closeRight' | 'closeAll';
  }

  /**
   * I18n namespace
   *
   * Locales type
   */
  namespace I18n {
    type RouteKey = import('@elegant-router/types').RouteKey;

    type LangType = 'en-US' | 'zh-CN' | 'vi-VN';

    type LangOption = {
      label: string;
      key: LangType;
    };

    type I18nRouteKey = Exclude<RouteKey, 'root' | 'not-found'>;

    type FormMsg = {
      required: string;
      invalid: string;
    };

    type Schema = {
      system: {
        title: string;
        updateTitle: string;
        updateContent: string;
        updateConfirm: string;
        updateCancel: string;
      };
      common: {
        action: string;
        add: string;
        addSuccess: string;
        backToHome: string;
        batchDelete: string;
        cancel: string;
        close: string;
        check: string;
        expandColumn: string;
        columnSetting: string;
        config: string;
        confirm: string;
        delete: string;
        deleteSuccess: string;
        confirmDelete: string;
        edit: string;
        warning: string;
        error: string;
        index: string;
        keywordSearch: string;
        logout: string;
        logoutConfirm: string;
        changePassword: string;
        changePasswordOld: string;
        changePasswordNew: string;
        changePasswordConfirm: string;
        changePasswordRequired: string;
        changePasswordTooShort: string;
        changePasswordMismatch: string;
        changePasswordSuccess: string;
        changePasswordSameAsOld: string;
        mustChangePasswordTitle: string;
        mustChangePasswordTip: string;
        twoFactor: {
          title: string;
          codePlaceholder: string;
          loginTip: string;
          setupLoginTip: string;
          required: string;
          enabledSince: string;
          disabledTip: string;
          start: string;
          scanTip: string;
          secretLabel: string;
          confirmEnable: string;
          recoveryTip: string;
          copy: string;
          copied: string;
          saved: string;
          disable: string;
          disablePassword: string;
          enabledSuccess: string;
          disabledSuccess: string;
          reset: string;
          resetConfirm: string;
          resetSuccess: string;
          tagTip: string;
        };
        lookForward: string;
        modify: string;
        modifySuccess: string;
        noData: string;
        operate: string;
        pleaseCheckValue: string;
        refresh: string;
        reset: string;
        search: string;
        switch: string;
        tip: string;
        trigger: string;
        update: string;
        updateSuccess: string;
        userCenter: string;
        yesOrNo: {
          yes: string;
          no: string;
        };
      };
      request: {
        logout: string;
        logoutMsg: string;
        logoutWithModal: string;
        logoutWithModalMsg: string;
        refreshToken: string;
        tokenExpired: string;
      };
      theme: {
        themeSchema: { title: string } & Record<UnionKey.ThemeScheme, string>;
        grayscale: string;
        colourWeakness: string;
        layoutMode: { title: string; reverseHorizontalMix: string } & Record<UnionKey.ThemeLayoutMode, string>;
        recommendColor: string;
        recommendColorDesc: string;
        themeColor: {
          title: string;
          followPrimary: string;
        } & Record<Theme.ThemeColorKey, string>;
        scrollMode: { title: string } & Record<UnionKey.ThemeScrollMode, string>;
        page: {
          animate: string;
          mode: { title: string } & Record<UnionKey.ThemePageAnimateMode, string>;
        };
        fixedHeaderAndTab: string;
        header: {
          height: string;
          breadcrumb: {
            visible: string;
            showIcon: string;
          };
          multilingual: {
            visible: string;
          };
          globalSearch: {
            visible: string;
          };
        };
        tab: {
          visible: string;
          cache: string;
          height: string;
          mode: { title: string } & Record<UnionKey.ThemeTabMode, string>;
        };
        sider: {
          inverted: string;
          width: string;
          collapsedWidth: string;
          mixWidth: string;
          mixCollapsedWidth: string;
          mixChildMenuWidth: string;
        };
        footer: {
          visible: string;
          fixed: string;
          height: string;
          right: string;
        };
        watermark: {
          visible: string;
          text: string;
          enableUserName: string;
        };
        themeDrawerTitle: string;
        pageFunTitle: string;
        configOperation: {
          copyConfig: string;
          copySuccessMsg: string;
          resetConfig: string;
          resetSuccessMsg: string;
        };
      };
      route: Record<I18nRouteKey, string>;
      page: {
        login: {
          common: {
            loginOrRegister: string;
            userNamePlaceholder: string;
            phonePlaceholder: string;
            codePlaceholder: string;
            passwordPlaceholder: string;
            confirmPasswordPlaceholder: string;
            codeLogin: string;
            confirm: string;
            back: string;
            validateSuccess: string;
            loginSuccess: string;
            welcomeBack: string;
          };
          pwdLogin: {
            title: string;
            rememberMe: string;
            forgetPassword: string;
            register: string;
            otherAccountLogin: string;
            otherLoginMode: string;
            superAdmin: string;
            admin: string;
            user: string;
          };
          codeLogin: {
            title: string;
            getCode: string;
            reGetCode: string;
            sendCodeSuccess: string;
            imageCodePlaceholder: string;
          };
          register: {
            title: string;
            agreement: string;
            protocol: string;
            policy: string;
          };
          resetPwd: {
            title: string;
          };
          bindWeChat: {
            title: string;
          };
        };
        about: {
          title: string;
          introduction: string;
          projectInfo: {
            title: string;
            version: string;
            latestBuildTime: string;
            githubLink: string;
            previewLink: string;
          };
          prdDep: string;
          devDep: string;
        };
        home: {
          branchDesc: string;
          greeting: string;
          weatherDesc: string;
          projectCount: string;
          todo: string;
          message: string;
          downloadCount: string;
          registerCount: string;
          schedule: string;
          study: string;
          work: string;
          rest: string;
          entertainment: string;
          visitCount: string;
          turnover: string;
          dealCount: string;
          projectNews: {
            title: string;
            moreNews: string;
            desc1: string;
            desc2: string;
            desc3: string;
            desc4: string;
            desc5: string;
          };
          creativity: string;
        };
        function: {
          tab: {
            tabOperate: {
              title: string;
              addTab: string;
              addTabDesc: string;
              closeTab: string;
              closeCurrentTab: string;
              closeAboutTab: string;
              addMultiTab: string;
              addMultiTabDesc1: string;
              addMultiTabDesc2: string;
            };
            tabTitle: {
              title: string;
              changeTitle: string;
              change: string;
              resetTitle: string;
              reset: string;
            };
          };
          multiTab: {
            routeParam: string;
            backTab: string;
          };
          toggleAuth: {
            toggleAccount: string;
            authHook: string;
            superAdminVisible: string;
            adminVisible: string;
            adminOrUserVisible: string;
          };
          request: {
            repeatedErrorOccurOnce: string;
            repeatedError: string;
            repeatedErrorMsg1: string;
            repeatedErrorMsg2: string;
          };
        };
        alova: {
          scenes: {
            captchaSend: string;
            autoRequest: string;
            visibilityRequestTips: string;
            pollingRequestTips: string;
            networkRequestTips: string;
            refreshTime: string;
            startRequest: string;
            stopRequest: string;
            requestCrossComponent: string;
            triggerAllRequest: string;
          };
        };
        manage: {
          common: {
            status: {
              enable: string;
              disable: string;
            };
          };
          role: {
            title: string;
            roleName: string;
            roleCode: string;
            roleStatus: string;
            roleDesc: string;
            form: {
              roleName: string;
              roleCode: string;
              roleStatus: string;
              roleDesc: string;
            };
            addRole: string;
            editRole: string;
            buttonAuth: string;
            permissionSaved: string;
          };
          user: {
            title: string;
            userName: string;
            userGender: string;
            nickName: string;
            userPhone: string;
            userEmail: string;
            userStatus: string;
            userRole: string;
            password: string;
            lastLogin: string;
            neverLoggedIn: string;
            unlock: string;
            unlockSuccess: string;
            lockedUntil: string;
            form: {
              userName: string;
              userGender: string;
              nickName: string;
              userPhone: string;
              userEmail: string;
              userStatus: string;
              userRole: string;
              password: string;
              passwordKeep: string;
            };
            addUser: string;
            editUser: string;
            gender: {
              male: string;
              female: string;
            };
          };
          menu: {
            home: string;
            title: string;
            id: string;
            parentId: string;
            menuType: string;
            menuName: string;
            routeName: string;
            routePath: string;
            pathParam: string;
            layout: string;
            page: string;
            i18nKey: string;
            icon: string;
            localIcon: string;
            iconTypeTitle: string;
            order: string;
            constant: string;
            keepAlive: string;
            href: string;
            hideInMenu: string;
            activeMenu: string;
            multiTab: string;
            fixedIndexInTab: string;
            query: string;
            button: string;
            buttonCode: string;
            buttonDesc: string;
            menuStatus: string;
            form: {
              home: string;
              menuType: string;
              menuName: string;
              routeName: string;
              routePath: string;
              pathParam: string;
              layout: string;
              page: string;
              i18nKey: string;
              icon: string;
              localIcon: string;
              order: string;
              keepAlive: string;
              href: string;
              hideInMenu: string;
              activeMenu: string;
              multiTab: string;
              fixedInTab: string;
              fixedIndexInTab: string;
              queryKey: string;
              queryValue: string;
              button: string;
              buttonCode: string;
              buttonDesc: string;
              menuStatus: string;
            };
            addMenu: string;
            editMenu: string;
            addChildMenu: string;
            readOnlyNote: string;
            type: {
              directory: string;
              menu: string;
            };
            iconType: {
              iconify: string;
              local: string;
            };
          };
        };
      };
      form: {
        required: string;
        userName: FormMsg;
        phone: FormMsg;
        pwd: FormMsg;
        confirmPwd: FormMsg;
        code: FormMsg;
        email: FormMsg;
      };
      dropdown: Record<Global.DropdownKey, string>;
      icon: {
        themeConfig: string;
        themeSchema: string;
        lang: string;
        fullscreen: string;
        fullscreenExit: string;
        reload: string;
        collapse: string;
        expand: string;
        pin: string;
        unpin: string;
      };
      datatable: {
        itemCount: string;
      };
      vnetPages: {
        qrPay: {
          tab: string;
          hint: string;
          enabled: string;
          enabledHint: string;
          bank: string;
          accountNo: string;
          accountName: string;
          accountNameHint: string;
          expireMinutes: string;
          autoConfirm: string;
          autoConfirmHint: string;
          source: string;
          online: string;
          offline: string;
          methodQr: string;
          statusReady: string;
          statusHubOnly: string;
          statusBroken: string;
          reasons: {
            off: string;
            no_account: string;
            hub_not_connected: string;
            hub_key: string;
            hub_no_source: string;
            hub_down: string;
            bank_down: string;
            bank_denied: string;
            bank_expired: string;
            bank_unlinked: string;
            bank_mismatch: string;
            save_failed: string;
          };
          createQr: string;
          scanHint: string;
          content: string;
          waiting: string;
          expiresIn: string;
          expired: string;
          paid: string;
          cancelQr: string;
          title: string;
          receivedAt: string;
          totalIn: string;
          amount: string;
          sender: string;
          contentCol: string;
          code: string;
          member: string;
          status: string;
          note: string;
          handledBy: string;
          order: string;
          allStatuses: string;
          confirm: string;
          assign: string;
          ignore: string;
          assignTitle: string;
          selectMember: string;
          ignoreConfirm: string;
          outgoing: string;
          searchPlaceholder: string;
          rawText: string;
          done: string;
          statuses: {
            matched: string;
            suggested: string;
            amount_mismatch: string;
            unmatched: string;
            assigned: string;
            ignored: string;
            unparsed: string;
          };
          qrLog: string;
          createdAt: string;
          paidAt: string;
          duration: string;
          bankArrivedAfter: string;
          createdBy: string;
          selfCreated: string;
          forTopup: string;
          forOrder: string;
          forCombo: string;
          qrSearchPlaceholder: string;
          qrStatuses: {
            pending: string;
            paid: string;
            expired: string;
            cancelled: string;
          };
        };
        common: {
          search: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          delete: string;
          detail: string;
          action: string;
          save: string;
          cancel: string;
          confirm: string;
          status: string;
          active: string;
          inactive: string;
          yes: string;
          no: string;
          back: string;
          loading: string;
          comingSoon: string;
          success: string;
          error: string;
          warning: string;
        };
        dashboard: {
          revenueToday: string;
          activeMachines: string;
          machine: string;
          member: string;
          startTime: string;
          duration: string;
          remaining: string;
          actions: string;
          topUp: string;
          orders: string;
          ordersTitle: string;
          noOrders: string;
          orderItems: string;
          orderTotal: string;
          orderTime: string;
          goOrders: string;
          stats: {
            members: string;
            onlineMachines: string;
            revenueToday: string;
          };
        };
        machines: {
          warnings: string;
          warnAdmin: string;
          warnAdminHint: string;
          warnNetwork: string;
          onlyWarnings: string;
          alertTitle: string;
          title: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          code: string;
          group: string;
          sessionCol: string;
          openCalling: string;
          openUnpaid: string;
          openOrdersHint: string;
          played: string;
          left: string;
          cpu: string;
          gpu: string;
          ram: string;
          disk: string;
          os: string;
          osPlaceholder: string;
          specsAuto: string;
          peripherals: string;
          noPeripherals: string;
          ip: string;
          lastHeartbeat: string;
          lastSeen: string;
          createdAt: string;
          updatedAt: string;
          detail: string;
          statusLabels: {
            offline: string;
            available: string;
            inUse: string;
          };
          form: {
            code: string;
            group: string;
            cpu: string;
            gpu: string;
            ram: string;
            disk: string;
            os: string;
            codeRequired: string;
            groupRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
            loadError: string;
            saveError: string;
          };
          tabs: {
            info: string;
            sessions: string;
            assets: string;
            remote: string;
          };
          remote: {
            wake: string;
            wakeSent: string;
            wakeConfirm: string;
            shutdown: string;
            restart: string;
            message: string;
            screenshot: string;
            sendNotification: string;
            notificationPlaceholder: string;
            send: string;
            confirmAction: string;
            actionSent: string;
            notificationSent: string;
            notificationError: string;
          };
          bulk: {
            selected: string;
            notifyOnline: string;
            notifyOnlineAll: string;
            message: string;
            restart: string;
            shutdown: string;
            wake: string;
            setGroup: string;
            clear: string;
            messageTitle: string;
            confirmPower: string;
            inUseWarn: string;
            wakeConfirm: string;
            done: string;
            offlineList: string;
            alreadyOnList: string;
            failedList: string;
            setGroupTitle: string;
            groupDone: string;
          };
          asset: {
            name: string;
            type: string;
            serial: string;
            status: string;
          };
        };
        members: {
          title: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          code: string;
          fullName: string;
          phone: string;
          email: string;
          balance: string;
          bonus: string;
          group: string;
          password: string;
          passwordPlaceholder: string;
          isActive: string;
          createdAt: string;
          lastLogin: string;
          detail: string;
          topUp: string;
          topUpAmount: string;
          topUpMethod: string;
          transactions: string;
          sessions: string;
          amount: string;
          type: string;
          method: string;
          reference: string;
          form: {
            fullName: string;
            phone: string;
            email: string;
            password: string;
            isActive: string;
            fullNameRequired: string;
            phoneRequired: string;
            passwordRequired: string;
            amountRequired: string;
            methodRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
            topUpSuccess: string;
            topUpError: string;
            loadError: string;
            saveError: string;
            loadDetailError: string;
          };
        };
        sessions: {
          title: string;
          activeSessions: string;
          totalActive: string;
          machineCode: string;
          member: string;
          startTime: string;
          duration: string;
          remaining: string;
          allStatus: string;
          filterMachine: string;
          filterMember: string;
          cost: string;
          endTime: string;
          status: string;
          running: string;
          ended: string;
          end: string;
          messages: {
            loadError: string;
            endConfirm: string;
            endSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
          };
        };
        shifts: {
          title: string;
          openShift: string;
          closeShift: string;
          handover: string;
          startTime: string;
          endTime: string;
          openingCash: string;
          closingCash: string;
          cashIn: string;
          cashOut: string;
          reason: string;
          amount: string;
          open: string;
          closed: string;
          user: string;
          singleShiftHint: string;
          form: {
            openingCash: string;
            closingCash: string;
            cashIn: string;
            cashOut: string;
            reason: string;
            handoverType: string;
            amountRequired: string;
            amountPlaceholder: string;
            handoverTypePlaceholder: string;
            reasonRequired: string;
          };
          messages: {
            loadError: string;
            openSuccess: string;
            openError: string;
            closeSuccess: string;
            closeError: string;
            handoverSuccess: string;
            handoverError: string;
          };
        };
        orders: {
          title: string;
          orderCode: string;
          type: string;
          member: string;
          total: string;
          createdAt: string;
          status: string;
          note: string;
          products: string;
          product: string;
          quantity: string;
          unitPrice: string;
          subtotal: string;
          statusLabels: {
            pending: string;
            confirmed: string;
            preparing: string;
            ready: string;
            served: string;
            completed: string;
            cancelled: string;
          };
          messages: {
            loadError: string;
            loadDetailError: string;
            updateSuccess: string;
            updateError: string;
            paymentConfirm: string;
            paymentSuccess: string;
          };
        };
        products: {
          title: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          name: string;
          category: string;
          price: string;
          description: string;
          image: string;
          imageUrl: string;
          supplier: string;
          isActive: string;
          hasStock: string;
          stockQuantity: string;
          currentStock: string;
          ingredients: string;
          unit: string;
          minStock: string;
          pricePerUnit: string;
          isRetail: string;
          nonRetail: string;
          optionGroups: string;
          optionName: string;
          optionIngredientHint: string;
          stockIn: string;
          stockOut: string;
          addIngredient: string;
          units: {
            piece: string;
            box: string;
            bottle: string;
            can: string;
            kg: string;
            liter: string;
            pack: string;
            bag: string;
            crate: string;
          };
          form: {
            name: string;
            category: string;
            price: string;
            nameRequired: string;
            priceRequired: string;
            categoryPlaceholder: string;
            uploadImage: string;
            note: string;
            quantityRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
            loadError: string;
            saveError: string;
            addIngredientSuccess: string;
            deleteIngredientSuccess: string;
            stockInSuccess: string;
            stockOutSuccess: string;
            noIngredients: string;
          };
        };
        categories: {
          title: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          name: string;
          icon: string;
          order: string;
          parent: string;
          parentPlaceholder: string;
          iconPlaceholder: string;
          form: {
            nameRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
            loadError: string;
            saveError: string;
          };
        };
        suppliers: {
          title: string;
          name: string;
          phone: string;
          email: string;
          addSupplier: string;
          form: {
            nameRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            loadError: string;
            saveError: string;
          };
        };
        stockTransactions: {
          title: string;
          createTransaction: string;
          product: string;
          transactionType: string;
          importLabel: string;
          exportLabel: string;
          quantity: string;
          unitPrice: string;
          totalPrice: string;
          before: string;
          after: string;
          createdAt: string;
          form: {
            productRequired: string;
            quantityRequired: string;
          };
          messages: {
            createTransactionSuccess: string;
            loadError: string;
            saveError: string;
          };
        };
        reports: {
          title: string;
          from: string;
          to: string;
          today: string;
          yesterday: string;
          last7Days: string;
          thisMonth: string;
          lastMonth: string;
          kind: string;
          kinds: {
            sale: string;
            topup: string;
            combo: string;
            refund: string;
            session: string;
          };
          employee: string;
          noEmployee: string;
          member: string;
          noMember: string;
          machine: string;
          noMachine: string;
          paymentMethod: string;
          product: string;
          promotion: string;
          noPromotion: string;
          searchPlaceholder: string;
          clearFilters: string;
          viewBy: string;
          lines: string;
          date: string;
          month: string;
          drillHint: string;
          moneyIn: string;
          moneyInHint: string;
          paidByBalance: string;
          paidByBalanceHint: string;
          discount: string;
          saleCount: string;
          topupCount: string;
          comboCount: string;
          sessionCount: string;
          totalSpent: string;
          time: string;
          code: string;
          note: string;
          amount: string;
          quantity: string;
          orders: string;
          topupTimes: string;
          sessions: string;
          hours: string;
          hourUnit: string;
          messages: {
            loadError: string;
          };
        };
        bookings: {
          title: string;
          customer: string;
          machineCode: string;
          from: string;
          to: string;
          deposit: string;
          checkIn: string;
          depositLockedHint: string;
          depositWalkInHint: string;
          depositRuleHint: string;
          statusLabels: {
            pending: string;
            confirmed: string;
            checkedIn: string;
            completed: string;
            cancelled: string;
            noShow: string;
          };
          messages: {
            loadError: string;
            checkInConfirm: string;
            checkInSuccess: string;
            cancelConfirm: string;
            cancelSuccess: string;
          };
        };
        promotions: {
          title: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          name: string;
          type: string;
          priority: string;
          isActive: string;
          validPeriod: string;
          conditions: string;
          rewards: string;
          luckySpinRewards: string;
          value: string;
          probability: string;
          maxPerDay: string;
          maxPerDayHint: string;
          promotionTypes: {
            percentage: string;
            fixed: string;
            combo: string;
          };
          form: {
            name: string;
            type: string;
            typePlaceholder: string;
            nameRequired: string;
            typeRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
            loadError: string;
            loadRewardsError: string;
            saveError: string;
          };
        };
        chat: {
          title: string;
          rooms: string;
          newRoom: string;
          noMessages: string;
          selectRoom: string;
          inputPlaceholder: string;
          send: string;
          createRoom: string;
          recipients: string;
          selectRecipients: string;
          messages: {
            selectAtLeastOne: string;
            loadRoomsError: string;
            loadMessagesError: string;
            sendError: string;
            createSuccess: string;
            createError: string;
          };
        };
        paymentMethods: {
          balance: string;
          giftCard: string;
          bonusBalance: string;
          topupCard: string;
        };
        settings: {
          payment: string;
          paymentHint: string;
          paymentName: string;
          paymentCode: string;
          paymentEnabled: string;
          addPaymentMethod: string;
          paymentCodeAuto: string;
          client: string;
          clientHint: string;
          tamperAction: string;
          tamperRestart: string;
          tamperShutdown: string;
          tamperHint: string;
          offlineLockSeconds: string;
          offlineRebootSeconds: string;
          offlineRebootHint: string;
          idleShutdownMinutes: string;
          idleShutdownHint: string;
          idleAction: string;
          idleActionShutdown: string;
          idleActionStandby: string;
          idleActionHint: string;
          blockedAppsTitle: string;
          blockedApps: string;
          blockedAppsPlaceholder: string;
          blockedAppsHint: string;
          hiddenShortcutsTitle: string;
          hiddenShortcuts: string;
          hiddenShortcutsPlaceholder: string;
          hiddenShortcutsHint: string;
          localAdminTitle: string;
          localAdminHint: string;
          localAdminUsername: string;
          localAdminPassword: string;
          localAdminPasswordPlaceholder: string;
          alerts: string;
          alertsHint: string;
          alertRepeatCount: string;
          alertRepeatCountHint: string;
          alertRepeatSeconds: string;
          alertRepeatSecondsHint: string;
          alertToggles: string;
          alertTogglesHint: string;
          alertTopup: string;
          alertOrder: string;
          alertUnpaidLeft: string;
          alertGearLeft: string;
          alertSessionEnded: string;
          alertCurfew: string;
          alertChat: string;
          features: string;
          featuresHint: string;
          attendanceEnabled: string;
          feedbackEnabled: string;
          twoFactorRequired: string;
          twoFactorHint: string;
          title: string;
          general: string;
          billing: string;
          printing: string;
          invoice: string;
          address: string;
          phone: string;
          email: string;
          timezone: string;
          pricing: string;
          pricePerHour: string;
          pricePerMinute: string;
          minMinutes: string;
          hourlyDiscount: string;
          limits: string;
          maxBookingsPerDay: string;
          maxBookingsPerMember: string;
          cancelBeforeMinutes: string;
          maxDebt: string;
          minSessionCharge: string;
          minSessionChargeHint: string;
          limitsHint: string;
          topup: string;
          topupPresets: string;
          topupHint: string;
          addPreset: string;
          topupBonus: string;
          topupBonusHint: string;
          topupBonusMin: string;
          topupBonusType: string;
          topupBonusValue: string;
          topupBonusFixed: string;
          topupBonusPercent: string;
          addTopupBonus: string;
          topupBonusMethods: string;
          invoiceHint: string;
          printerMoved: string;
          invoiceTitle: string;
          invoiceFooter: string;
          taxCode: string;
          messages: {
            saveSuccess: string;
            saveError: string;
          };
        };
        errorLogs: {
          title: string;
          source: string;
          kind: string;
          message: string;
          location: string;
          count: string;
          reporter: string;
          lastSeen: string;
          firstSeen: string;
          requestId: string;
          version: string;
          detail: string;
          noDetail: string;
          resolve: string;
          resolveSuccess: string;
          resolvedAt: string;
          statuses: { open: string; resolved: string; all: string };
          sources: { server: string; admin: string; client: string };
          kinds: { error: string; warn: string; panic: string; crash: string };
        };
        audit: {
          title: string;
          action: string;
          target: string;
          from: string;
          to: string;
          id: string;
          user: string;
          description: string;
          time: string;
          messages: {
            loadError: string;
          };
        };
        combos: {
          title: string;
          searchPlaceholder: string;
          add: string;
          edit: string;
          name: string;
          type: string;
          fixedSlot: string;
          prepaid: string;
          price: string;
          isActive: string;
          from: string;
          to: string;
          minutes: string;
          form: {
            name: string;
            type: string;
            price: string;
            minutes: string;
            nameRequired: string;
            typeRequired: string;
            priceRequired: string;
            minutesRequired: string;
          };
          messages: {
            addSuccess: string;
            editSuccess: string;
            deleteConfirm: string;
            deleteSuccess: string;
            loadError: string;
            saveError: string;
          };
        };
        backups: {
          title: string;
          createBackup: string;
          fileName: string;
          size: string;
          status: string;
          createdAt: string;
          completed: string;
          running: string;
          failed: string;
          restore: string;
          messages: {
            loadError: string;
            createConfirm: string;
            creating: string;
            restoreConfirm: string;
            restoring: string;
            deleteConfirm: string;
            deleteSuccess: string;
          };
        };
        realtime: {
          orderTitle: string;
          orderBody: string;
          topupTitle: string;
          topupBody: string;
          chatTitle: string;
          sessionEndedTitle: string;
          sessionEndedBody: string;
          curfewTitle: string;
          curfewBody: string;
          unpaidLeftTitle: string;
          unpaidLeftEnded: string;
          unpaidLeftOffline: string;
          gearLeftTitle: string;
          gearLeftEnded: string;
          gearLeftOffline: string;
          guest: string;
          pendingTitle: string;
          pendingOrders: string;
          pendingTopups: string;
          reasons: {
            slot_ended: string;
            minutes_exhausted: string;
            curfew_window: string;
            max_minor_hours: string;
            out_of_balance: string;
          };
        };
      };
    };

    type GetI18nKey<T extends Record<string, unknown>, K extends keyof T = keyof T> = K extends string
      ? T[K] extends Record<string, unknown>
        ? `${K}.${GetI18nKey<T[K]>}`
        : K
      : never;

    type I18nKey = GetI18nKey<Schema>;

    type TranslateOptions<Locales extends string> = import('vue-i18n').TranslateOptions<Locales>;

    interface $T {
      (key: I18nKey): string;
      (key: I18nKey, plural: number, options?: TranslateOptions<LangType>): string;
      (key: I18nKey, defaultMsg: string, options?: TranslateOptions<I18nKey>): string;
      (key: I18nKey, list: unknown[], options?: TranslateOptions<I18nKey>): string;
      (key: I18nKey, list: unknown[], plural: number): string;
      (key: I18nKey, list: unknown[], defaultMsg: string): string;
      (key: I18nKey, named: Record<string, unknown>, options?: TranslateOptions<LangType>): string;
      (key: I18nKey, named: Record<string, unknown>, plural: number): string;
      (key: I18nKey, named: Record<string, unknown>, defaultMsg: string): string;
    }
  }

  /** Service namespace */
  namespace Service {
    /** Other baseURL key */
    type OtherBaseURLKey = 'demo';

    interface ServiceConfigItem {
      /** The backend service base url */
      baseURL: string;
      /** The proxy pattern of the backend service base url */
      proxyPattern: string;
    }

    interface OtherServiceConfigItem extends ServiceConfigItem {
      key: OtherBaseURLKey;
    }

    /** The backend service config */
    interface ServiceConfig extends ServiceConfigItem {
      /** Other backend service config */
      other: OtherServiceConfigItem[];
    }

    interface SimpleServiceConfig extends Pick<ServiceConfigItem, 'baseURL'> {
      other: Record<OtherBaseURLKey, string>;
    }

    /** The backend service response data */
    type Response<T = unknown> = {
      /** The backend service response code */
      code: string;
      /** The backend service response message */
      message: string;
      /** The backend service response data */
      data: T;
    };

    /** The demo backend service response data */
    type DemoResponse<T = unknown> = {
      /** The backend service response code */
      status: string;
      /** The backend service response message */
      message: string;
      /** The backend service response data */
      result: T;
    };
  }
}
